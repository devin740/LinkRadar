package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkcheck"
)

// checkable: providers the built-in checker supports.
var checkable = linkcheck.Supported

const checkerVersion = linkcheck.Version

// MapCheckState maps checker states to ours. "uncertain" is split by its summary so
// that rate limits / captchas / login walls never become "invalid".
func MapCheckState(state, summary string) string {
	switch state {
	case "ok":
		return "valid"
	case "bad":
		return "invalid"
	case "locked":
		return "needs_code"
	case "unsupported":
		return "unsupported"
	}
	s := strings.ToLower(summary)
	switch {
	case strings.Contains(s, "登录") || strings.Contains(s, "login"):
		return "needs_login"
	case strings.Contains(s, "403") || strings.Contains(s, "429") || strings.Contains(s, "频繁") || strings.Contains(s, "验证") || strings.Contains(s, "captcha") || strings.Contains(s, "限制"):
		return "restricted"
	}
	return "unknown"
}

func nextCheckDelay(state string, base time.Duration) time.Duration {
	switch state {
	case "valid", "needs_code":
		return base
	case "invalid":
		return 30 * 24 * time.Hour // re-check later; never auto-delete
	case "unsupported":
		return 90 * 24 * time.Hour
	}
	return 24 * time.Hour // unknown / restricted / login: try again tomorrow
}

type dueLink struct {
	id       int64
	provider string
	url      string
	raw      string
	code     string
}

// handleCheckLinks checks a bounded batch of due share links. It has its own lane and
// worker count so checking never starves discovery. A batch where almost everything comes
// back "invalid" is treated as a checker failure and not applied.
func (rt *Runtime) handleCheckLinks(ctx context.Context, j *jobs.Job) (Outcome, error) {
	st := rt.Settings.Get(ctx)
	if !st.LinkCheckEnabled {
		return Outcome{State: "succeeded", Result: "link checks disabled in settings"}, nil
	}
	var batch []dueLink
	err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		provs := []string{}
		for p := range checkable {
			provs = append(provs, p)
		}
		rows, err := tx.Query(ctx, `SELECT id, provider, canonical_url, raw_uri, share_code FROM resource_links
			WHERE status='active' AND provider = ANY($1) AND check_due_at <= now()
			ORDER BY (check_state='unchecked') DESC, check_due_at LIMIT $2 FOR UPDATE SKIP LOCKED`, provs, st.CheckBatch)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d dueLink
			if err := rows.Scan(&d.id, &d.provider, &d.url, &d.raw, &d.code); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, d)
		}
		rows.Close()
		for _, d := range batch {
			// claim: push due time forward so a crash does not cause a tight retry loop
			if _, err := tx.Exec(ctx, `UPDATE resource_links SET check_due_at = now() + interval '1 hour' WHERE id=$1`, d.id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	if len(batch) == 0 {
		return Outcome{State: "succeeded", Result: map[string]int{"checked": 0}}, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	results := make([]linkcheck.Result, len(batch))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4) // per-host spacing in the fetcher keeps each netdisk polite
	for i, d := range batch {
		wg.Add(1)
		go func(i int, d dueLink) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = rt.Checker.Check(cctx, d.url, d.code)
		}(i, d)
	}
	wg.Wait()
	invalid := 0
	healthy := map[string]bool{} // providers with evidence the checker works right now
	for i, r := range results {
		switch r.State {
		case "bad":
			invalid++
		case "ok", "locked":
			healthy[batch[i].provider] = true
		}
	}
	anomaly := len(batch) >= 8 && float64(invalid)/float64(len(batch)) >= 0.8
	if anomaly {
		// Mostly "invalid": only trust it for providers whose checker is demonstrably working
		// (a valid/needs-code result in this batch or within the last 24 hours).
		for p := range checkable {
			if healthy[p] {
				continue
			}
			var recent int
			_ = rt.Pool.QueryRow(ctx, `SELECT count(*) FROM check_records c JOIN resource_links l ON l.id=c.link_id
				WHERE l.provider=$1 AND c.applied AND c.state IN ('valid','needs_code') AND c.checked_at > now() - interval '24 hours'`, p).Scan(&recent)
			healthy[p] = recent > 0
		}
		held := 0
		for i, r := range results {
			if r.State == "bad" && !healthy[batch[i].provider] {
				held++
			}
		}
		if held > 0 {
			rt.Event(ctx, "warn", "checker_anomaly", "", fmt.Sprintf("检查批次 %d/%d 判为失效；其中 %d 条所属平台近期没有成功检查记录，疑似检查器故障，暂不应用", invalid, len(batch), held), nil)
		}
	}
	counts := map[string]int{}
	for i, r := range results {
		d := batch[i]
		state := MapCheckState(r.State, r.Summary)
		applied := !(anomaly && state == "invalid" && !healthy[d.provider])
		raw, _ := json.Marshal(r)
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO check_records (link_id, state, reason, checker, checker_version, raw, applied) VALUES ($1,$2,$3,'linkcheck',$4,$5,$6)`,
			d.id, state, r.Summary, checkerVersion, raw, applied)
		if !applied {
			_, _ = rt.Pool.Exec(ctx, `UPDATE resource_links SET check_due_at = now() + interval '6 hours' WHERE id=$1`, d.id)
			counts["not_applied"]++
			continue
		}
		counts[state]++
		_, _ = rt.Pool.Exec(ctx, `UPDATE resource_links SET check_state=$2, check_reason=$3, checked_at=now(),
			check_due_at = now() + $4 * interval '1 second', updated_at=now() WHERE id=$1`, d.id, state, r.Summary, int(nextCheckDelay(state, st.CheckInterval()).Seconds()))
	}
	return Outcome{State: "succeeded", Result: counts}, nil
}
