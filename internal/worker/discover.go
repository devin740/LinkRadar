package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"
)

// LoadSource reads a source row.
func (rt *Runtime) LoadSource(ctx context.Context, id string) (sources.Source, error) {
	var s sources.Source
	err := rt.Pool.QueryRow(ctx, `SELECT id, kind, name, base_url, entry_urls, capabilities,
    CASE WHEN id='directory' THEN config || coalesce((SELECT jsonb_build_object('directory_seeds',config->'seeds',
 'auto_crawl',enabled AND config @> '{"auto_crawl":true}' AND NOT config @> '{"no_extract":true}',
 'auto_continuous',enabled AND config @> '{"auto_crawl":true,"auto_continuous":true}' AND NOT config @> '{"no_extract":true}')
 FROM sources WHERE id='webcrawl'),'{}'::jsonb)
    ELSE config END, enabled, interval_seconds, backfill_enabled,
		request_interval_ms, max_concurrency, page_budget, item_budget, timeout_seconds, max_retries, cooldown_seconds FROM sources WHERE id=$1`, id).
		Scan(&s.ID, &s.Kind, &s.Name, &s.BaseURL, &s.EntryURLs, &s.Capabilities, &s.Config, &s.Enabled, &s.IntervalSeconds, &s.BackfillEnabled,
			&s.RequestIntervalMS, &s.MaxConcurrency, &s.PageBudget, &s.ItemBudget, &s.TimeoutSeconds, &s.MaxRetries, &s.CooldownSeconds)
	return s, err
}

// directIngest ingests candidates straight into the library (used by sync sources whose
// cursor must only move after the page is durably stored).
func (rt *Runtime) directIngest(runID int64) func(ctx context.Context, cands []ingest.Candidate) ([]ingest.ItemResult, error) {
	return func(ctx context.Context, cands []ingest.Candidate) ([]ingest.ItemResult, error) {
		results := rt.Pipeline.IngestBatch(ctx, cands)
		newLinks := 0
		var failed []string
		agg := map[string]int{}
		for _, r := range results {
			agg[r.Status]++
			newLinks += r.NewLinks
			if r.Status == "failed" {
				failed = append(failed, r.ItemKey+": "+r.Error)
			}
		}
		addRunStats(ctx, rt.Pool, runID, agg, newLinks)
		if len(failed) > 0 {
			return results, fmt.Errorf("%d/%d items failed to ingest, first: %s", len(failed), len(results), failed[0])
		}
		return results, nil
	}
}

func addRunStats(ctx context.Context, db jobs.Querier, runID int64, agg map[string]int, newLinks int) error {
	if runID == 0 {
		return nil
	}
	tag, err := db.Exec(ctx, `UPDATE crawl_runs SET stats = stats || jsonb_build_object(
		'created', coalesce((stats->>'created')::int,0) + $2::int,
		'updated', coalesce((stats->>'updated')::int,0) + $3::int,
		'unchanged', coalesce((stats->>'unchanged')::int,0) + $4::int,
		'rejected', coalesce((stats->>'rejected')::int,0) + $5::int,
		'ingest_failed', coalesce((stats->>'ingest_failed')::int,0) + $6::int,
		'new_links', coalesce((stats->>'new_links')::int,0) + $7::int) WHERE id=$1`,
		runID, agg["created"], agg["updated"], agg["unchanged"], agg["rejected"], agg["failed"], newLinks)
	if err == nil && tag.RowsAffected() == 0 {
		return errors.New("missing crawl run")
	}
	return err
}

// BuildAdapter constructs the adapter for a source.
func (rt *Runtime) BuildAdapter(src sources.Source, runID int64) (sources.Adapter, error) {
	switch src.Kind {
	case "metadata":
		feed, err := metadata.Find(src.ID)
		if err != nil {
			return nil, err
		}
		if _, err := rt.Fetch.ValidateURL(src.BaseURL, nil); err != nil {
			return nil, err
		}
		feed.Endpoint = src.BaseURL
		return &catalogAdapter{feed: feed}, nil
	case "native_dht":
		if rt.Native != nil {
			return rt.Native, nil
		}
		return &sources.NativeDHT{}, nil
	case "bitmagnet":
		return sources.NewBitmagnet(os.Getenv("LR_BITMAGNET_URL"))
	case "site":
		return sources.NewSiteAdapter(src)
	case "sitemap":
		return sources.NewSitemapAdapter(src)
	case "rss":
		return sources.NewRSSAdapter(src)
	case "netsearch":
		var cfg harvestConfig
		_ = json.Unmarshal(src.Config, &cfg)
		return &harvestAdapter{rt: rt, manual: cfg.Topics, perRun: cfg.TopicsPerRun}, nil
	case "github":
		return &githubAdapter{rt: rt}, nil
	case "search":
		return nil, errors.New("搜索引擎按需调用（用户搜索与关键词采集），不单独调度")
	case "directory":
		var cfg crawler.Config
		if err := json.Unmarshal(src.Config, &cfg); err != nil {
			return nil, err
		}
		return &crawler.Directory{Crawler: &crawler.Crawler{Pool: rt.Pool, Fetch: rt.Fetch, Classify: rt.SiteRules, Cfg: cfg, CPUPercent: func(ctx context.Context) int { return rt.Settings.Get(ctx).CrawlerCPU }}}, nil
	case "webcrawl":
		var cfg crawler.Config
		_ = json.Unmarshal(src.Config, &cfg)
		return &crawler.Crawler{Pool: rt.Pool, Fetch: rt.Fetch, Ingest: rt.directIngest(runID), Classify: rt.SiteRules, Cfg: cfg, Render: rt.Render}, nil
	}
	return nil, fmt.Errorf("unknown source kind %q", src.Kind)
}

type discoverPayload struct {
	SourceID string `json:"source_id"`
	Mode     string `json:"mode"`
}

// acquireCursor leases a source cursor for one job. The holder is "<worker>#<job id>"; the
// lease is also released as soon as the holding job is no longer running under a live lease
// (crashed worker -> job reaped), so recovery never waits for the cursor lease to time out.
func (rt *Runtime) acquireCursor(ctx context.Context, sourceID, lane, holder string) (json.RawMessage, bool, error) {
	if _, err := rt.Pool.Exec(ctx, `INSERT INTO source_cursors (source_id, lane) VALUES ($1,$2) ON CONFLICT DO NOTHING`, sourceID, lane); err != nil {
		return nil, false, err
	}
	var cur json.RawMessage
	err := rt.Pool.QueryRow(ctx, `UPDATE source_cursors c SET lease_owner=$3, lease_until=now() + interval '30 minutes', updated_at=now()
		WHERE c.source_id=$1 AND c.lane=$2 AND (c.lease_until IS NULL OR c.lease_until < now() OR c.lease_owner=$3 OR c.lease_owner = ''
			OR (c.lease_owner NOT LIKE 'snapshot:%' AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.state='running' AND j.lease_until > now() AND (j.lease_owner || '#' || j.id::text || '#' || j.generation::text) = c.lease_owner)))
		RETURNING c.cursor`, sourceID, lane, holder).Scan(&cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	return cur, err == nil, err
}

func (rt *Runtime) releaseCursor(ctx context.Context, sourceID, lane, holder string) {
	_, _ = rt.Pool.Exec(ctx, `UPDATE source_cursors SET lease_owner='', lease_until=NULL WHERE source_id=$1 AND lane=$2 AND lease_owner=$3`, sourceID, lane, holder)
}

func (rt *Runtime) handleDiscover(ctx context.Context, j *jobs.Job) (Outcome, error) {
	var p discoverPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return Outcome{}, &HandlerError{Err: err}
	}
	if p.Mode != "backfill" {
		p.Mode = "incremental"
	}
	src, err := rt.LoadSource(ctx, p.SourceID)
	if err != nil {
		return Outcome{}, &HandlerError{Err: fmt.Errorf("load source: %w", err)}
	}
	if src.Kind == "native_dht" && !sources.NativeDHTEnabled() {
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "native DHT disabled"}}, nil
	}
	if !src.Enabled { // Queued and manual jobs must respect revoked consent.
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "source disabled"}}, nil
	}
	if j.Priority < 50 && rt.Settings.Get(ctx).CollectionPaused {
		// Scheduling advanced the timestamp before the pause. Leave this unstarted
		// run due, so a resume does not lose the current interval (up to hours).
		_, err := rt.Pool.Exec(ctx, `UPDATE sources SET
 next_run_at=CASE WHEN $2='incremental' THEN least(next_run_at,now()) ELSE next_run_at END,
 next_backfill_at=CASE WHEN $2='backfill' THEN least(next_backfill_at,now()) ELSE next_backfill_at END
 WHERE id=$1`, src.ID, p.Mode)
		if err != nil {
			return Outcome{}, &HandlerError{Err: err, Retryable: true}
		}

		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "collection paused in settings"}}, nil
	}
	// A source in cooldown is not crawled by queued retries either; only a manual run may.
	var cooling bool
	if err := rt.Pool.QueryRow(ctx, `SELECT coalesce(cooldown_until > now(), false) FROM sources WHERE id=$1`, src.ID).Scan(&cooling); err != nil {
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	if cooling && j.Priority < 50 {
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "source in cooldown"}}, nil
	}
	holder := fmt.Sprintf("%s#%d#%d", rt.Owner, j.ID, j.Generation)
	lane := p.Mode
	cursor, ok, err := rt.acquireCursor(ctx, src.ID, lane, holder)
	if err != nil {
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	if !ok {
		// Another run of this source holds the cursor: skip; the scheduler dispatches again.
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "cursor busy (another run of this source is active)"}}, nil
	}
	defer rt.releaseCursor(context.Background(), src.ID, lane, holder)

	var runID int64
	if err := rt.Pool.QueryRow(ctx, `INSERT INTO crawl_runs (job_id, source_id, mode) VALUES ($1,$2,$3) RETURNING id`, j.ID, src.ID, p.Mode).Scan(&runID); err != nil {
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	_, _ = rt.Pool.Exec(ctx, `UPDATE sources SET last_run_at=now() WHERE id=$1`, src.ID)
	adapter, err := rt.BuildAdapter(src, runID)
	if catalog, ok := adapter.(*catalogAdapter); ok && catalog.feed.HasDistributions() {
		catalog.preferred = rt.Settings.Get(ctx).CollectionLanguage
	}
	if web, ok := adapter.(*crawler.Crawler); ok {
		web.Cfg.PreferredLanguage = rt.Settings.Get(ctx).CollectionLanguage
		web.CPUPercent = func(ctx context.Context) int { return rt.Settings.Get(ctx).CrawlerCPU }
	}
	if err != nil {
		rt.finishRun(context.Background(), runID, src, p.Mode, nil, err)
		return Outcome{}, &HandlerError{Err: err}
	}
	// Leave headroom for the local DB and interactive searches. Never
	// increase an operator's explicitly lower crawl budget.
	if rt.Desktop && (src.Kind == "webcrawl" || src.Kind == "directory") {
		var limits crawler.DesktopLimits
		if err := json.Unmarshal(src.Config, &limits); err != nil {
			return Outcome{}, &HandlerError{Err: err}
		}
		limits = limits.Effective(src.PageBudget, src.MaxConcurrency)
		src.PageBudget, src.MaxConcurrency = limits.Pages, limits.Workers
	}
	env := &sources.Env{
		Fetch:           rt.Fetch,
		Source:          src,
		Lane:            "background",
		CoolingSamplers: rt.coolingSamplers,
		KnownHashes: func(ctx context.Context, hashes []string) map[string]bool {
			keys := make([]string, len(hashes))
			for i, h := range hashes {
				keys[i] = "btih:" + h
			}
			rows, err := rt.Pool.Query(ctx, `SELECT item_key FROM source_items WHERE source_id=$1 AND fetch_state='ok' AND item_key=ANY($2::text[])`, src.ID, keys)
			if err != nil {
				return nil
			}
			defer rows.Close()
			known := map[string]bool{}
			for rows.Next() {
				var key string
				if rows.Scan(&key) != nil {
					return nil
				}
				known[strings.TrimPrefix(key, "btih:")] = true
			}
			if rows.Err() != nil {
				return nil
			}
			return known
		},
		Known: func(ctx context.Context, key string) (sources.KnownItem, bool) {
			var k sources.KnownItem
			var lf *time.Time
			err := rt.Pool.QueryRow(ctx, `SELECT last_fetched_at, fetch_state FROM source_items WHERE source_id=$1 AND item_key=$2`, src.ID, key).Scan(&lf, &k.FetchState)
			if err != nil {
				return k, false
			}
			if lf != nil {
				k.LastFetched = *lf
			}
			return k, true
		},
		SaveSample: func(url string, status int, body []byte, reason string) {
			if len(body) > 256<<10 {
				body = body[:256<<10]
			}
			_, _ = rt.Pool.Exec(context.Background(), `INSERT INTO raw_samples (source_id, url, status_code, reason, body) VALUES ($1,$2,$3,$4,$5)`, src.ID, url, status, reason, body)
		},
	}
	if src.Kind == "site" || src.Kind == "sitemap" || src.Kind == "rss" {
		env.CheckRobots = crawler.RobotsGate(rt.Pool, rt.Fetch)
	}
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	res, derr := adapter.Discover(runCtx, env, p.Mode, cursor)
	if ctx.Err() != nil {
		rt.interruptRun(runID)
		return Outcome{}, ctx.Err()
	}
	if res == nil {
		res = &sources.Result{}
	}
	if n := sources.DropBoilerplate(res.Candidates, 4); n > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("dropped %d boilerplate link occurrences (same share on >=4 pages of this run)", n))
		kept := res.Candidates[:0]
		for _, c := range res.Candidates {
			if len(c.Links) > 0 {
				kept = append(kept, c)
			}
		}
		res.Candidates = kept
	}
	// Persist candidates into the staging area, item bookkeeping and the cursor in ONE
	// transaction: the cursor never advances past items that were not durably recorded.
	staged := 0
	err = pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		if a, ok := adapter.(*catalogAdapter); ok && derr == nil && len(a.docs) > 0 {
			// A disable while a slow feed was being fetched must also fence its write.
			var enabled bool
			if err := tx.QueryRow(ctx, "SELECT enabled FROM sources WHERE id=$1 AND kind='metadata' FOR SHARE", src.ID).Scan(&enabled); err != nil {
				return err
			}
			if !enabled {
				return errors.New("metadata source disabled during discovery")
			}
			if err := a.store(ctx, tx, rt.Pipeline.Engine(), res); err != nil {
				return err
			}
		}
		if err := fenceJob(ctx, tx, j); err != nil {
			return err
		}
		if spider, ok := adapter.(*crawler.Crawler); ok && derr == nil && spider.NextDiscovery.After(time.Now()) {
			// A saved configuration change must still wake the crawler immediately.
			if _, err := tx.Exec(ctx, `UPDATE sources SET next_run_at=greatest(next_run_at,$2)
             WHERE id=$1 AND config=$3::jsonb AND next_run_at>now()`, src.ID, spider.NextDiscovery, src.Config); err != nil {
				return err
			}
		}
		if src.Kind == "webcrawl" && len(res.Candidates) > 0 {
			n, err := tx.CopyFrom(ctx, pgx.Identifier{"staged_items"}, []string{"source_id", "item_key", "run_id", "payload"},
				pgx.CopyFromSlice(len(res.Candidates), func(i int) ([]any, error) {
					c := res.Candidates[i]
					data, err := json.Marshal(c)
					return []any{src.ID, c.ItemKey, runID, data}, err
				}))
			if err != nil {
				return err
			}
			staged = int(n)
		} else {
			for _, c := range res.Candidates {
				if src.ID == "native-dht" && src.Kind == "native_dht" {
					c.Meta.Profile = c.VerifiedProfile
					c.Meta.ExtraNames = c.VerifiedNames
				}
				b, _ := json.Marshal(c)
				if _, err := tx.Exec(ctx, `INSERT INTO staged_items (source_id, item_key, run_id, payload) VALUES ($1,$2,$3,$4)`, src.ID, c.ItemKey, runID, b); err != nil {
					return err
				}
				staged++
			}
		}
		for _, it := range res.Items {
			if _, err := tx.Exec(ctx, `INSERT INTO source_items (source_id, item_key, page_url, title, last_fetched_at, fetch_state, fetch_error)
				VALUES ($1,$2,$3,$4, CASE WHEN $5 = 'failed' THEN NULL ELSE now() END, $5, $6)
				ON CONFLICT (source_id, item_key) DO UPDATE SET last_listed_at=now(), title=EXCLUDED.title,
					last_fetched_at = CASE WHEN EXCLUDED.fetch_state='failed' THEN source_items.last_fetched_at ELSE now() END,
					fetch_state=EXCLUDED.fetch_state, fetch_error=EXCLUDED.fetch_error`,
				src.ID, it.ItemKey, it.PageURL, it.Title, it.State, it.Error); err != nil {
				return err
			}
		}
		if len(res.Cursor) > 0 && (derr == nil || len(res.Candidates) > 0 || src.Kind == "netsearch") {
			if src.Kind == "native_dht" {
				if err := checkpointSamplers(ctx, tx, res.SamplerCooldowns); err != nil {
					return err
				}
			}
			if tag, err := tx.Exec(ctx, `UPDATE source_cursors SET cursor=$3, updated_at=now() WHERE source_id=$1 AND lane=$2 AND lease_owner=$4`,
				src.ID, lane, []byte(res.Cursor), holder); err != nil {
				return err
			} else if tag.RowsAffected() != 1 {
				return errors.New("cursor lease lost")
			}
		}
		if staged > 0 {
			spec := jobs.Spec{Kind: "ingest_staged", Lane: jobs.LaneBackground, Priority: stagingPriority, DedupeKey: "ingest_staged"}
			if src.Kind == "native_dht" {
				spec.Lane = jobs.LaneDHT
				spec.DedupeKey = "ingest_staged:" + src.ID
				spec.Payload = map[string]string{"source_id": src.ID}
			}
			if _, _, err := jobs.Enqueue(ctx, tx, spec); err != nil {
				return err
			}
		}
		if p.Mode == "backfill" && res.Done {
			if _, err := tx.Exec(ctx, `UPDATE sources SET backfill_done=true WHERE id=$1`, src.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			rt.interruptRun(runID)
			return Outcome{}, ctx.Err()
		}
		rt.finishRun(context.Background(), runID, src, p.Mode, res, fmt.Errorf("persist batch: %w", err))
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	rt.finishRun(context.Background(), runID, src, p.Mode, res, derr)
	if derr != nil {
		kind := fetch.KindOf(derr)
		var fe *fetch.Error
		var retryAfter time.Duration
		if errors.As(derr, &fe) {
			retryAfter = fe.RetryAfter
		}
		retry := kind == fetch.KindNetwork || kind == fetch.KindTimeout || kind == fetch.KindServer || kind == fetch.KindThrottled || kind == ""
		if len(res.Candidates) > 0 {
			return Outcome{State: "partial", Result: map[string]any{"run_id": runID, "error": derr.Error(), "staged": staged}}, nil
		}
		return Outcome{}, &HandlerError{Err: derr, Retryable: retry && src.Kind != "netsearch" && src.Kind != "native_dht", RetryAfter: retryAfter}
	}
	state := "succeeded"
	if res.Partial {
		state = "partial"
	}
	return Outcome{State: state, Result: map[string]any{"run_id": runID, "staged": staged, "stats": res.Stats, "zero_reason": res.ZeroReason, "notes": res.Notes}}, nil
}

// A shutdown or pause is not a network failure. Leave the cursor, source
// cooldown and failure counters untouched and let runJob return the lease.
func (rt *Runtime) interruptRun(runID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = rt.Pool.Exec(ctx, `UPDATE crawl_runs SET status='partial',zero_reason='interrupted',finished_at=now() WHERE id=$1 AND finished_at IS NULL`, runID)
}

func (rt *Runtime) finishRun(ctx context.Context, runID int64, src sources.Source, mode string, res *sources.Result, derr error) {
	status := "completed"
	zero := ""
	var stats sources.Stats
	var notes []string
	if res != nil {
		stats = res.Stats
		zero = res.ZeroReason
		notes = res.Notes
		if res.Partial {
			status = "partial"
		}
		if res.Stats.Candidates == 0 && zero == sources.ZeroNoUpdates && derr == nil {
			status = "no_updates"
		}
	}
	errText := ""
	if derr != nil {
		errText = derr.Error()
		if res == nil || res.Stats.Candidates == 0 {
			status = "failed"
			if fetch.KindOf(derr) == fetch.KindTimeout || errors.Is(derr, context.DeadlineExceeded) {
				status = "timeout"
			}
			if zero == "" {
				zero = sources.ZeroReasonFor(derr)
			}
		} else {
			status = "partial"
		}
	}
	fields := map[string]any{"list_pages": stats.ListPages, "list_items": stats.ListItems, "new_items": stats.NewItems, "detail_pages": stats.DetailPages,
		"dht": stats.DHT, "web_yield": stats.WebYield, "detail_errors": stats.DetailErrors, "candidates": stats.Candidates, "links": stats.Links, "skipped_known": stats.Skipped, "requests": stats.Requests, "notes": notes}
	if src.Kind == "github" {
		fields["site_projects"] = stats.SiteProjects
	}
	if src.Kind == "github" || src.Kind == "directory" {
		fields["created"] = stats.NewItems
		fields["updated"] = max(0, stats.Candidates-stats.NewItems)
	}
	sb, _ := json.Marshal(fields)
	_, _ = rt.Pool.Exec(ctx, `UPDATE crawl_runs SET status=$2, zero_reason=$3, stats = stats || $4::jsonb, error=$5, finished_at=now() WHERE id=$1`,
		runID, status, zero, sb, errText)

	yield, _ := json.Marshal(map[string]any{"run_id": runID, "mode": mode, "status": status, "zero_reason": zero, "candidates": stats.Candidates, "links": stats.Links, "at": time.Now().UTC()})
	restricted := zero == sources.ZeroRestricted || zero == sources.ZeroRateLimited || zero == sources.ZeroLoginRequired
	if src.ID != "netsearch" {
		report := netsearch.EngineReport{Requests: stats.Requests, Pages: stats.ListPages + stats.DetailPages, Raw: stats.ListItems, Candidates: stats.Candidates}
		_ = rt.Pool.QueryRow(ctx, `SELECT coalesce((stats->>'new_links')::int,0),greatest(0,extract(epoch from finished_at-started_at)*1000)::bigint FROM crawl_runs WHERE id=$1`, runID).Scan(&report.New, &report.Took)
		if src.Kind == "github" || src.Kind == "directory" {
			report.New = stats.NewItems
		}
		if status == "timeout" {
			report.Error = "timeout"
		} else if restricted {
			report.Error = "access_restricted"
		} else if derr != nil {
			report.Error = "failed"
		}
		if err := daily(ctx, rt.Pool, "collect", src.ID, "und", "all", false, report, 0); err != nil {
			slog.Warn("daily source counters", "err", err)
		}
	}
	if derr == nil || (!restricted && res != nil && res.Stats.Candidates > 0) {
		srcStatus := "ok"
		if status == "partial" {
			srcStatus = "degraded"
		}
		// a clean run clears the previous error; a partial one keeps it only when it has its own
		_, _ = rt.Pool.Exec(ctx, `UPDATE sources SET status=$2, last_success_at=now(), consecutive_failures=0, last_yield=$3,
			last_error = CASE WHEN $2 = 'ok' THEN $4 WHEN $4 = '' THEN last_error ELSE $4 END,
			last_error_kind = CASE WHEN $2 = 'ok' THEN '' ELSE last_error_kind END, updated_at=now() WHERE id=$1`, src.ID, srcStatus, yield, errText)
		return
	}
	// Failure: back off this source only (others keep running). Restricted / rate limited /
	// login sources cool down with exponential backoff instead of hammering the site.
	kind := zero
	cooldown := time.Duration(src.CooldownSeconds) * time.Second
	if cooldown <= 0 {
		cooldown = 15 * time.Minute
	}
	var fe *fetch.Error
	if errors.As(derr, &fe) && fe.RetryAfter > cooldown {
		cooldown = fe.RetryAfter
	}
	var failures int
	_ = rt.Pool.QueryRow(ctx, `UPDATE sources SET consecutive_failures = consecutive_failures + 1, last_error=$2, last_error_kind=$3, last_yield=$4, updated_at=now()
		WHERE id=$1 RETURNING consecutive_failures`, src.ID, errText, kind, yield).Scan(&failures)
	if kind == sources.ZeroRestricted || kind == sources.ZeroRateLimited || kind == sources.ZeroLoginRequired || failures >= 3 {
		mult := 1 << max(0, min(failures-1, 6))
		d := cooldown * time.Duration(mult)
		// UDP routing may recover long before the normal site backoff expires.
		// Keep the operator's minimum interval and any explicit Retry-After.
		if src.Kind == "native_dht" && kind == sources.ZeroNetwork {
			d = min(d, max(cooldown, 30*time.Minute))
		}
		if d > 24*time.Hour {
			d = 24 * time.Hour
		}
		_, _ = rt.Pool.Exec(ctx, `UPDATE sources SET status='cooldown', cooldown_until = now() + $2 * interval '1 second' WHERE id=$1`, src.ID, int(d.Seconds()))
		rt.Event(ctx, "warn", "source_cooldown", src.ID, fmt.Sprintf("来源 %s 进入冷却 %s：%s", src.ID, d.Round(time.Minute), kind), map[string]any{"error": errText, "failures": failures})
	} else {
		_, _ = rt.Pool.Exec(ctx, `UPDATE sources SET status='error' WHERE id=$1`, src.ID)
	}
}

// ---------------- staged items -> library ----------------

func (rt *Runtime) handleIngestStaged(ctx context.Context, j *jobs.Job) (Outcome, error) {
	var filter string
	if j != nil && j.Lane == jobs.LaneDHT {
		var p discoverPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return Outcome{}, err
		}
		filter = p.SourceID
	}
	total := map[string]int{}
	for range 2000 {
		state := ""
		err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
			var id int64
			var run *int64
			var sourceID string
			var payload []byte
			var attempts int
			err := tx.QueryRow(ctx, `SELECT id,run_id,payload,attempts,source_id FROM staged_items WHERE state='pending' AND next_attempt_at<=now() AND ($1::text='' OR source_id=$1) ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`, filter).Scan(&id, &run, &payload, &attempts, &sourceID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			var result ingest.ItemResult
			// A savepoint rolls back all candidate effects while retaining the claim.
			err = pgx.BeginFunc(ctx, tx, func(sub pgx.Tx) error {
				var c ingest.Candidate
				if e := json.Unmarshal(payload, &c); e != nil {
					return e
				}
				if sourceID == "native-dht" && c.SourceID == sourceID {
					c.VerifiedProfile = c.Meta.Profile
					c.VerifiedNames = c.Meta.ExtraNames
				}
				r, e := rt.Pipeline.IngestTx(ctx, sub, c)
				if e != nil {
					return e
				}
				result = r
				if r.Uncertain && r.ResourceID > 0 && rt.LLM.Enabled() {
					if _, _, e = jobs.Enqueue(ctx, sub, jobs.Spec{Kind: "classify_model", Lane: jobs.LaneMaintenance, Payload: map[string]int64{"resource_id": r.ResourceID}, DedupeKey: fmt.Sprintf("classify_model:%d", r.ResourceID), MaxAttempts: 2}); e != nil {
						return e
					}
				}
				data, e := json.Marshal(r)
				if e != nil {
					return e
				}
				if _, e = sub.Exec(ctx, `UPDATE staged_items SET state='done',processed_at=now(),attempts=attempts+1,last_error='',result=$2 WHERE id=$1`, id, data); e != nil {
					return e
				}
				if run != nil {
					return addRunStats(ctx, sub, *run, map[string]int{r.Status: 1}, r.NewLinks)
				}
				return nil
			})
			if err != nil {
				state = "retry"
				next := "pending"
				if attempts >= 4 {
					state = "failed"
					next = "failed"
					if run != nil {
						if e := addRunStats(ctx, tx, *run, map[string]int{"failed": 1}, 0); e != nil {
							return e
						}
					}
				}
				if _, e := tx.Exec(ctx, `UPDATE staged_items SET attempts=attempts+1,last_error=left($2,500),state=$3,next_attempt_at=clock_timestamp()+(attempts+1)*interval '2 minutes' WHERE id=$1`, id, err.Error(), next); e != nil {
					return e
				}
			} else {
				state = result.Status
			}
			return fenceJob(ctx, tx, j)
		})
		if err != nil {
			return Outcome{}, &HandlerError{Err: err, Retryable: true}
		}
		if state == "" {
			break
		}
		total[state]++
	}
	return Outcome{State: "succeeded", Result: total}, nil
}
func fenceJob(ctx context.Context, tx pgx.Tx, j *jobs.Job) error {
	if j == nil || j.ID == 0 {
		return nil
	}
	var ok int
	return tx.QueryRow(ctx, `SELECT 1 FROM jobs WHERE id=$1 AND generation=$2 AND state='running' AND lease_until>clock_timestamp() FOR SHARE`, j.ID, j.Generation).Scan(&ok)
}
