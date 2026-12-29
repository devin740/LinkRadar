package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"log/slog"
	"net/url"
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
	case strings.Contains(s, "受限") || strings.Contains(s, "403") || strings.Contains(s, "429") || strings.Contains(s, "频繁") || strings.Contains(s, "验证") || strings.Contains(s, "captcha") || strings.Contains(s, "限制"):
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

// Apply publisher policy to the file host as well as the listing host.
// A disallowed check stays unverified. It is never proof of a dead link.
type publisherProbe struct {
	client *fetch.Fetcher
	gate   func(context.Context, *url.URL, time.Duration) (time.Duration, error)
}

func (p publisherProbe) Do(ctx context.Context, raw string, opts fetch.Options) (*fetch.Response, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, &fetch.Error{Kind: fetch.KindRestricted}
	}
	interval, err := p.gate(ctx, u, opts.RequestInterval)
	if err != nil {
		return nil, err
	}
	opts.RequestInterval = interval
	opts.NoRedirect = true
	opts.AllowedHosts = []string{u.Hostname()}
	return p.client.Do(ctx, raw, opts)
}

type dueLink struct {
	publisher bool
	id        int64
	provider  string
	url       string
	raw       string
	code      string
	claim     time.Time
}

// Pull a bounded window per provider before rotating hosts. A large, older
// import from a single drive can otherwise hide every direct URL for days.
// Manual requests take precedence. Recent searches reserve at most half the
// batch, then the oldest due link of each provider gets a turn.
// Reserve a bounded share for links found on operator sites so a bulk import
// cannot delay their first check. Keep the manual queue and normal fair lanes.
const dueChecksSQL = `WITH operator_links AS (
 SELECT id,seen FROM (
 SELECT l.id,max(e.first_seen_at) seen,
 row_number() OVER (PARTITION BY lower(split_part(l.canonical_url,'/',3)) ORDER BY max(e.first_seen_at) DESC,l.id) turn
 FROM (SELECT link_id,first_seen_at FROM link_occurrences
       WHERE source_id LIKE 'web:%' AND first_seen_at>now()-interval '1 day'
       ORDER BY first_seen_at DESC LIMIT ($2::int*25)) e
 JOIN resource_links l ON l.id=e.link_id
 WHERE l.status='active' AND l.provider=ANY($1) AND l.check_state='unchecked' AND l.check_due_at<=now()
 GROUP BY l.id) sites ORDER BY turn,seen DESC,id LIMIT ($2::int*3/4)
), search_links AS (
 SELECT l.id, max(e.observed_at) AS seen
 FROM (SELECT link_id, observed_at FROM search_evidence
       WHERE observed_at>now()-interval '30 minutes' ORDER BY observed_at DESC LIMIT ($2::int*25)) e
 JOIN resource_links l ON l.id=e.link_id
 WHERE l.status='active' AND l.provider=ANY($1) AND l.check_state='unchecked' AND l.check_due_at<=now()
 GROUP BY l.id ORDER BY seen DESC,l.id LIMIT ($2::int/2)
),
 recent AS (
 SELECT id,max(seen) seen FROM (SELECT * FROM operator_links UNION ALL SELECT * FROM search_links) t
 GROUP BY id ORDER BY max(seen) DESC,id LIMIT ($2::int*3/4)),
 due AS (
 (SELECT id FROM resource_links WHERE manual_check_at IS NOT NULL AND status='active'
  AND provider=ANY($1) AND check_due_at<=now() ORDER BY manual_check_at,id LIMIT $2)
 UNION
 (SELECT q.id FROM unnest($1::text[]) AS p(name) CROSS JOIN LATERAL (
    SELECT id FROM resource_links WHERE status='active' AND provider=p.name AND check_due_at<=now()
    ORDER BY check_due_at,id LIMIT ($2::int * CASE WHEN p.name='direct' THEN 8 ELSE 1 END)
  ) q)
 UNION SELECT id FROM recent
), ranked AS (
 SELECT l.id, recent.seen,
  row_number() OVER (PARTITION BY provider ORDER BY manual_check_at NULLS FIRST,recent.seen NULLS FIRST,check_due_at,id) AS provider_seq,
  row_number() OVER (PARTITION BY
  CASE WHEN provider='direct' THEN lower(split_part(canonical_url,'/',3)) ELSE provider END
  ORDER BY recent.seen DESC NULLS LAST,check_due_at,id) AS seq
 FROM due JOIN resource_links l USING(id) LEFT JOIN recent USING(id)
)
SELECT l.id,l.provider,l.canonical_url,l.raw_uri,l.share_code
FROM ranked JOIN resource_links l USING(id)
WHERE l.status='active' AND l.check_due_at<=now() AND l.provider=ANY($1)
ORDER BY l.manual_check_at NULLS LAST,(ranked.seen IS NOT NULL) DESC,(ranked.provider_seq=1) DESC,
 ranked.seq,ranked.seen DESC NULLS LAST,l.check_due_at,l.id LIMIT $2 FOR UPDATE OF l SKIP LOCKED`

// Don't let a slow batch of scheduled rechecks delay the first verdict
// on a submitted page. The regular lane still picks up overflow and retries.
// Bound the occurrence scan, and use the same row leases and anomaly guard.
const firstChecksSQL = `WITH fresh AS (
 SELECT link_id,max(first_seen_at) seen FROM (
 SELECT link_id,first_seen_at FROM link_occurrences
 WHERE source_id LIKE 'web:%' AND first_seen_at>now()-interval '30 minutes'
 ORDER BY first_seen_at DESC LIMIT 256) o GROUP BY link_id
 )
 SELECT l.id,l.provider,l.canonical_url,l.raw_uri,l.share_code
 FROM fresh f JOIN resource_links l ON l.id=f.link_id
 WHERE l.status='active' AND l.provider=ANY($1) AND l.check_state='unchecked' AND l.check_due_at<=now()
 ORDER BY l.manual_check_at NULLS LAST,f.seen DESC,l.id LIMIT $2 FOR UPDATE OF l SKIP LOCKED`

func (rt *Runtime) firstCheckLoop(ctx context.Context) {
	for ctx.Err() == nil {
		if !rt.blocked(jobs.LaneCheck) && !rt.Settings.Get(ctx).CollectionPaused {
			if _, err := rt.checkBatch(ctx, firstChecksSQL, 8); err != nil && ctx.Err() == nil {
				slog.Warn("submitted link checks", "err", err)
			}
		}
		sleep(ctx, 3*time.Second)
	}
}

// handleCheckLinks checks a bounded batch of due share links. It has its own lane and
// worker count so checking never starves discovery. A batch where almost everything comes
// back "invalid" is treated as a checker failure and not applied.
func (rt *Runtime) handleCheckLinks(ctx context.Context, j *jobs.Job) (Outcome, error) {
	return rt.checkBatch(ctx, dueChecksSQL, rt.Settings.Get(ctx).CheckBatch)
}

func (rt *Runtime) checkBatch(ctx context.Context, query string, limit int) (Outcome, error) {
	st := rt.Settings.Get(ctx)
	if !st.LinkCheckEnabled || (rt.Desktop && st.DesktopNetworkPaused) {
		return Outcome{State: "succeeded", Result: "link checks disabled in settings"}, nil
	}
	var batch []dueLink
	err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		provs := []string{}
		for p := range checkable {
			provs = append(provs, p)
		}
		rows, err := tx.Query(ctx, query, provs, min(limit, st.CheckBatch))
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
		if err := rows.Err(); err != nil {
			return err
		}
		for i, d := range batch {
			// claim: push due time forward so a crash does not cause a tight retry loop
			if err := tx.QueryRow(ctx, `UPDATE resource_links SET check_due_at = now() + interval '1 hour' WHERE id=$1 RETURNING check_due_at,
  provider='direct' AND EXISTS(SELECT 1 FROM resources r WHERE r.id=resource_links.resource_id
  AND r.origin_source='webcrawl' AND r.meta->>'upstream_type' LIKE 'release:%')`, d.id).Scan(&batch[i].claim, &batch[i].publisher); err != nil {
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
	official := &linkcheck.Checker{Fetch: publisherProbe{rt.Fetch, crawler.RobotsGate(rt.Pool, rt.Fetch)}}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8) // per-host spacing in the fetcher keeps each netdisk polite
	for i, d := range batch {
		wg.Add(1)
		go func(i int, d dueLink) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			checker := rt.Checker
			if d.publisher {
				checker = official
			}
			results[i] = checker.Check(cctx, d.url, d.code)
		}(i, d)
	}
	wg.Wait()
	hold := suspiciousProviders(batch, results)
	held := 0
	counts := map[string]int{}
	for i, r := range results {
		d := batch[i]
		state := MapCheckState(r.State, r.Summary)
		apply := !(state == "invalid" && hold[d.provider])
		delay := nextCheckDelay(state, st.CheckInterval())
		if !apply {
			delay = 6 * time.Hour
		}
		matched, err := rt.applyCheck(ctx, d, r, state, delay, apply)
		if err != nil {
			return Outcome{}, &HandlerError{Err: err, Retryable: true}
		}
		switch {
		case !matched:
			counts["superseded"]++
		case !apply:
			counts["not_applied"]++
			held++
		default:
			counts[state]++
		}
	}
	if held > 0 {
		rt.Event(ctx, "warn", "checker_anomaly", "", fmt.Sprintf("同一平台集中报告失效，暂缓更新 %d 条链接，6 小时后重试", held), nil)
	}
	return Outcome{State: "succeeded", Result: counts}, nil
}

// A healthy provider must not mask a simultaneous outage at another one.
func suspiciousProviders(batch []dueLink, results []linkcheck.Result) map[string]bool {
	total, bad := map[string]int{}, map[string]int{}
	confirmed, hold := map[string]bool{}, map[string]bool{}
	allBad := 0
	for i, r := range results {
		p := batch[i].provider
		total[p]++
		switch r.State {
		case linkcheck.Bad:
			bad[p]++
			allBad++
		case linkcheck.OK, linkcheck.Locked:
			confirmed[p] = true
		}
	}
	global := len(batch) >= 8 && allBad*5 >= len(batch)*4
	for p, n := range total {
		hold[p] = !confirmed[p] && (global || n >= 8 && bad[p]*5 >= n*4)
	}
	return hold
}

// Claim, address and code must still match. One statement commits the decision
// and audit record together, or skips both if the target changed in flight.
func (rt *Runtime) applyCheck(ctx context.Context, d dueLink, r linkcheck.Result, state string, delay time.Duration, apply bool) (bool, error) {
	raw, _ := json.Marshal(r)
	tag, err := rt.Pool.Exec(ctx, `WITH changed AS (
	UPDATE resource_links SET
		check_state=CASE WHEN $6 THEN $2 ELSE check_state END,
		check_reason=CASE WHEN $6 THEN $3 ELSE check_reason END,
		checked_at=CASE WHEN $6 THEN now() ELSE checked_at END,
		manual_check_at=NULL,check_due_at=now()+$7::int*interval '1 second',updated_at=now()
	WHERE id=$1 AND status='active' AND check_due_at=$8 AND canonical_url=$9 AND share_code=$10 RETURNING id)
	INSERT INTO check_records(link_id,state,reason,checker,checker_version,raw,applied)
	SELECT id,$2,$3,'linkcheck',$4,$5,$6 FROM changed`, d.id, state, r.Summary, checkerVersion, raw, apply, int(delay.Seconds()), d.claim, d.url, d.code)
	return tag.RowsAffected() > 0, err
}
