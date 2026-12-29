// Package worker runs the scheduler and job handlers. Collection runs entirely here,
// independent of web traffic: once a source is enabled it is scheduled from the database.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkcheck"
	"github.com/devin740/LinkRadar/internal/llm"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/render"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/sysstat"
	"github.com/devin740/LinkRadar/internal/version"
)

const Version = version.Version

type Runtime struct {
	bookSubjects  crawler.BookSubjects
	rotation      atomic.Uint64
	network       networkScope
	wake          chan struct{}
	Desktop       bool // local agent reserves capacity for separate collection workloads
	Native        *sources.NativeDHT
	diskPaused    atomic.Bool
	recoveryUntil atomic.Int64
	nextSample    time.Time
	Probe         func(context.Context) string
	Pool          *pgxpool.Pool
	Cfg           *config.Config
	Queue         *jobs.Queue
	Fetch         *fetch.Fetcher
	Pipeline      *ingest.Pipeline
	Search        *netsearch.Client
	Engines       []netsearch.Engine // nil: the built-in engines (tests substitute their own)
	Checker       *linkcheck.Checker
	SiteRules     *crawler.SiteClassifier
	Render        *render.Renderer
	LLM           *llm.Classifier
	Settings      *settings.Store
	Owner         string
	handlers      map[string]Handler
	startedAt     time.Time
}

// Outcome is returned by handlers.
type Outcome struct {
	State  string // succeeded | partial
	Result any
}

// HandlerError lets handlers control retry behaviour.
type HandlerError struct {
	Err        error
	Retryable  bool
	RetryAfter time.Duration
}

func (e *HandlerError) Error() string { return e.Err.Error() }
func (e *HandlerError) Unwrap() error { return e.Err }

type Handler func(ctx context.Context, j *jobs.Job) (Outcome, error)

func New(pool *pgxpool.Pool, cfg *config.Config) *Runtime {
	host, _ := os.Hostname()
	owner := fmt.Sprintf("%s-%d-%04d", host, os.Getpid(), rand.Intn(10000))
	rt := &Runtime{
		wake:      make(chan struct{}, 1),
		Pool:      pool,
		Cfg:       cfg,
		Queue:     &jobs.Queue{Pool: pool, Owner: owner, Lease: cfg.LeaseDuration},
		Fetch:     fetch.New(pool, cfg.FetchMaxBytes, cfg.UserAgent, cfg.AllowPrivateFetch, cfg.FetchProxy),
		Pipeline:  ingest.New(pool, ingest.Options{AutoPublish: cfg.AutoPublish, HideAdult: cfg.HideAdult}),
		Owner:     owner,
		SiteRules: &crawler.SiteClassifier{},
		startedAt: time.Now(),
	}
	rt.Search = &netsearch.Client{Fetch: rt.Fetch, Pool: pool}
	rt.Render = render.New(cfg.BrowserURL, cfg.BrowserSlots)
	rt.Checker = &linkcheck.Checker{Fetch: rt.Fetch}
	rt.Settings = settings.NewStore(pool, cfg)
	rt.LLM = llm.New(cfg)
	if rt.LLM.Enabled() {
		rt.Pipeline.OnUncertain = func(ctx context.Context, id int64) {
			_, _, _ = jobs.Enqueue(ctx, pool, jobs.Spec{Kind: "classify_model", Lane: jobs.LaneMaintenance, Payload: map[string]int64{"resource_id": id},
				DedupeKey: fmt.Sprintf("classify_model:%d", id), MaxAttempts: 2})
		}
	}
	rt.handlers = map[string]Handler{
		"saved_matches":  rt.handleSaved,
		"discover":       rt.handleDiscover,
		"ingest_staged":  rt.handleIngestStaged,
		"online_search":  rt.handleOnlineSearch,
		"check_links":    rt.handleCheckLinks,
		"classify_model": rt.handleClassifyModel,
		"reclassify":     rt.handleReclassify,
		"retention":      rt.handleRetention,
		"backup":         rt.handleBackup,
	}
	return rt
}

// Event records an operational event (pruned by retention).
func (rt *Runtime) Event(ctx context.Context, level, kind, source, msg string, data any) {
	b, _ := json.Marshal(data)
	if data == nil {
		b = []byte("{}")
	}
	_, err := rt.Pool.Exec(ctx, `INSERT INTO events (level, kind, source_id, message, data) VALUES ($1,$2,$3,$4,$5)`, level, kind, source, msg, b)
	if err != nil {
		slog.Warn("event insert failed", "err", err)
	}
	slog.Info(msg, "kind", kind, "source", source, "level", level)
}

// reclassifyOnRuleChange queues a full reclassification when the rule set (or category tree)
// differs from the one the library was last classified with, e.g. after an upgrade that
// adds subcategories. Manually locked categories are kept by the reclassify job.
func (rt *Runtime) reclassifyOnRuleChange(ctx context.Context) {
	v := rt.Pipeline.Engine().Version()
	err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		change, err := tx.Exec(ctx, `INSERT INTO classifier_progress(target,ceiling) SELECT $1,coalesce(max(id),0) FROM resources
 ON CONFLICT(singleton) DO UPDATE SET target=excluded.target,ceiling=excluded.ceiling,cursor_id=0,processed=0,changed=0,locked=0,failures=0,completed_at=null WHERE classifier_progress.target<>excluded.target`, v)
		if err != nil {
			return err
		}
		// Prioritize the newest releases once per rule change. Keep the
		// full-pass cursor untouched so recovery can never skip old rows.
		if change.RowsAffected() > 0 {
			rows, err := tx.Query(ctx, `WITH recent AS (
                SELECT id FROM resources ORDER BY id DESC LIMIT 500
            ), unresolved AS (
                SELECT id FROM resources WHERE category='uncategorized' AND status='published' ORDER BY id DESC LIMIT 2000
            ), catalogues AS (
                SELECT id FROM resources WHERE category IN ('course','windows','linux','macos')
                  AND status='published' AND meta->>'upstream_type' IN ('release:software','release:course')
                ORDER BY (category='course') DESC, id DESC LIMIT 8000
            )
            SELECT id FROM resources JOIN (SELECT id FROM recent UNION SELECT id FROM catalogues UNION SELECT id FROM unresolved) batch USING(id)
            WHERE status='published' AND category<>'adult' AND NOT ('category'=ANY(manual_locks))
            ORDER BY (category='uncategorized') DESC,(category='course') DESC,id DESC`)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			for len(ids) > 0 {
				n := min(len(ids), reclassifyBatch)
				_, _, err = jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Priority: 1, Payload: map[string]any{"ids": ids[:n], "target": v}, DedupeKey: fmt.Sprintf("reclassify:recent:%s:%d", v, ids[0])})
				if err != nil {
					return err
				}
				ids = ids[n:]
			}
		}
		return queueClassification(ctx, tx, v)
	})
	if err != nil {
		slog.Warn("queue reclassify", "err", err)
	}
}
func queueClassification(ctx context.Context, tx pgx.Tx, v string) error {
	var after int64
	err := tx.QueryRow(ctx, `SELECT cursor_id FROM classifier_progress WHERE target=$1 AND completed_at IS NULL`, v).Scan(&after)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, _, err = jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Priority: -1, Payload: map[string]any{"target": v, "after_id": after}, DedupeKey: fmt.Sprintf("reclassify:%s:%d", v, after)})
	return err
}

func (rt *Runtime) lanes() map[string]int {
	lanes := map[string]int{
		jobs.LaneBackground:  rt.Cfg.WorkersBackground,
		jobs.LaneInteractive: rt.Cfg.WorkersInteractive,
		jobs.LaneCheck:       rt.Cfg.WorkersCheck,
		jobs.LaneMaintenance: rt.Cfg.WorkersMaintenance,
	}
	// A slow site, a multi-minute GitHub scan or an old backfill queue must
	// never hold up feeds, processing of staged data, or the other directories.
	if rt.Desktop && rt.Cfg.WorkersBackground > 0 {
		delete(lanes, jobs.LaneBackground)
		lanes["other"] = rt.Cfg.WorkersBackground
		for _, group := range []string{"rss", "ingest", "github", "directory", "webcrawl", "netsearch"} {
			lanes[group] = 1
		}
	}
	// Web crawl jobs can occupy every background worker for minutes.
	if sources.NativeDHTEnabled() && rt.Cfg.WorkersBackground > 0 {
		lanes[jobs.LaneDHT] = 1
	}
	return lanes
}

// Run starts the scheduler and lane workers until ctx is cancelled.
func (rt *Runtime) Run(ctx context.Context) error {
	if rt.Cfg.DemoMode {
		<-ctx.Done()
		return nil
	}
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		return fmt.Errorf("load rules: %w", err)
	}
	var wg sync.WaitGroup
	rt.diskPaused.Store(rt.lastDiskPause(ctx))
	rt.updatePressure(ctx)
	wg.Go(func() { rt.monitorPressure(ctx) })
	if rt.diskPaused.Load() {
		wg.Go(func() {
			for rt.diskPaused.Load() && ctx.Err() == nil {
				sleep(ctx, 5*time.Second)
			}
			if ctx.Err() == nil {
				rt.reclassifyOnRuleChange(ctx)
				rt.seedHarvestTopics(ctx)
			}
		})
	} else {
		rt.reclassifyOnRuleChange(ctx)
		rt.seedHarvestTopics(ctx)
	}

	if rt.Desktop {
		rt.applySettings(ctx)
	}
	rt.syncNetwork(ctx)

	rt.Event(ctx, "info", "worker_start", "", "worker started "+rt.Owner, map[string]any{"version": Version})
	wg.Go(func() { rt.MonitorExit(ctx) })
	if rt.Cfg.WorkersCheck > 0 {
		wg.Go(func() { rt.firstCheckLoop(ctx) })
	}
	if rt.Cfg.WorkersBackground > 0 {
		for slot := range 2 {
			wg.Go(func() { rt.submittedLoop(ctx, slot) })
		}
	}
	lanes := rt.lanes()
	for lane, n := range lanes {
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(lane string, i int) {
				defer wg.Done()
				rt.laneLoop(ctx, lane)
			}(lane, i)
		}
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		rt.schedulerLoop(ctx)
	}()
	<-ctx.Done()
	wg.Wait()
	ctx2, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rt.stopHeartbeat(ctx2)
	rt.Event(ctx2, "info", "worker_stop", "", "worker stopped "+rt.Owner, nil)
	return nil
}

func (rt *Runtime) laneLoop(ctx context.Context, lane string) {
	for ctx.Err() == nil {
		if rt.blocked(lane) || (laneCollects(lane) && rt.Settings.Get(ctx).CollectionPaused) {
			sleep(ctx, 3*time.Second)
			continue
		}
		work := rt.jobContext(ctx, lane)
		if work.Err() != nil {
			continue
		}
		var j *jobs.Job
		var err error
		switch lane {
		case jobs.LaneBackground:
			// With even a single server worker, rotate the first claim among all
			// engines and general work. Fall back to the existing priority queue.
			groups := [...]string{"directory", "webcrawl", "github", "general"}
			j, err = rt.Queue.ClaimBackground(work, groups[(rt.rotation.Add(1)-1)%uint64(len(groups))])
			if err == nil && j == nil {
				j, err = rt.Queue.Claim(work, lane)
			}
		case "other", "rss", "ingest", "github", "directory", "webcrawl", "netsearch":
			j, err = rt.Queue.ClaimBackground(work, lane)
		default:
			j, err = rt.Queue.Claim(work, lane)
		}
		if err != nil {
			if work.Err() != nil {
				continue
			}
			if ctx.Err() == nil {
				slog.Warn("claim failed", "lane", lane, "err", err)
			}
			sleep(ctx, 5*time.Second)
			continue
		}
		if j == nil {
			idle := time.Duration(1000+rand.Intn(1500)) * time.Millisecond
			if lane == jobs.LaneInteractive {
				// a visitor is waiting on interactive jobs (online search): pick them up fast
				idle = time.Duration(250+rand.Intn(250)) * time.Millisecond
			}
			sleep(work, idle)
			continue
		}
		rt.runJob(work, j)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Keep lightweight maintenance available while suspending write-heavy
// classification and backups, even when already queued before the stop.
func (rt *Runtime) releaseLease(ctx context.Context, j *jobs.Job, delaySeconds int) {
	if _, err := rt.Pool.Exec(ctx, `UPDATE jobs SET state='queued', attempts=greatest(attempts-1,0), lease_owner='', lease_until=NULL,
 run_after=now()+make_interval(secs=>$4) WHERE id=$1 AND lease_owner=$2 AND generation=$3 AND state='running' AND lease_until>clock_timestamp()`,
		j.ID, rt.Owner, j.Generation, delaySeconds); err != nil {
		slog.Warn("could not return job lease", "job", j.ID, "err", err)
	}
}

func (rt *Runtime) runJob(parent context.Context, j *jobs.Job) {
	guarded := laneCollects(j.Lane) || j.Kind == "backup" || j.Kind == "reclassify" || j.Kind == "classify_model"
	if guarded && rt.diskPaused.Load() {
		rt.releaseLease(parent, j, 30)
		return
	}
	h, ok := rt.handlers[j.Kind]
	if !ok {
		_ = rt.Queue.Fail(parent, j, fmt.Errorf("unknown job kind %q", j.Kind), false, 0)
		return
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// A scheduled discovery claimed during a manual pause is already due
	// in sources. Finish it once instead of racing its handler with a requeue.
	if j.Kind == "discover" && j.Priority < 50 && rt.Settings.Get(ctx).CollectionPaused {
		if err := rt.Queue.Complete(ctx, j, "succeeded", map[string]string{"skipped": "collection paused in settings"}); err != nil {
			slog.Warn("complete paused discovery", "job", j.ID, "err", err)
		}
		return
	}
	// Return in-flight collection work without consuming a retry on a storage stop.
	var paused atomic.Bool
	if guarded {
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				if rt.diskPaused.Load() || (laneCollects(j.Lane) && rt.Settings.Get(ctx).CollectionPaused) {
					paused.Store(true)
					cancel()
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
	// Heartbeat keeps the lease; losing it cancels the handler.
	go func() {
		t := time.NewTicker(rt.Cfg.LeaseDuration / 3)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := rt.Queue.Heartbeat(ctx, j); err != nil {
					slog.Warn("lease lost, cancelling job", "job", j.ID, "err", err)
					cancel()
					return
				}
			}
		}
	}()
	start := time.Now()
	out, err := func() (o Outcome, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = &HandlerError{Err: fmt.Errorf("panic: %v", r), Retryable: true}
			}
		}()
		return h(ctx, j)
	}()
	bg, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err != nil {
		var he *HandlerError
		retry, after := true, time.Duration(0)
		if errors.As(err, &he) {
			retry, after = he.Retryable, he.RetryAfter
		}
		if parent.Err() != nil || paused.Load() {
			delay := 0
			if paused.Load() {
				delay = 30
			}
			rt.releaseLease(bg, j, delay)
			return
		}
		slog.Warn("job failed", "job", j.ID, "kind", j.Kind, "attempt", j.Attempts, "err", err)
		_ = rt.Queue.Fail(bg, j, err, retry, after)
		return
	}
	if err := rt.Queue.Complete(bg, j, out.State, out.Result); err != nil {
		slog.Warn("complete failed", "job", j.ID, "err", err)
	}
	slog.Debug("job done", "job", j.ID, "kind", j.Kind, "took", time.Since(start))
}

// ---------------- scheduler ----------------

const schedulerLockID = 7731002

// WakeScheduler applies a desktop policy change without waiting for the
// periodic tick. Concurrent requests are coalesced.
func (rt *Runtime) WakeScheduler() {
	rt.syncNetwork(nil)
	select {
	case rt.wake <- struct{}{}:
	default:
	}
}

func (rt *Runtime) schedulerLoop(ctx context.Context) {
	// Schedule from the completed transaction. With a wall-clock ticker an
	// early tick can miss a 20s next_run_at by milliseconds and waste 10s.
	const period = 10 * time.Second
	t := time.NewTimer(period)
	defer t.Stop()
	rulesAt := time.Now()
	for {
		rt.heartbeat(ctx)
		if err := rt.scheduleTick(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("scheduler tick failed", "err", err)
		}
		if time.Since(rulesAt) > time.Minute {
			if err := rt.Pipeline.ReloadRules(ctx); err == nil {
				rulesAt = time.Now()
			}
		}
		t.Reset(period)
		select {
		case <-ctx.Done():
			return
		case <-rt.wake:
		case <-t.C:
		}
	}
}

func (rt *Runtime) heartbeat(ctx context.Context) {
	info, _ := json.Marshal(map[string]any{"lanes": rt.lanes(), "llm": rt.LLM.Enabled(), "sys": sysstat.Read(), "disk_paused": rt.diskPaused.Load(),
		"render": rt.Render != nil})
	_, _ = rt.Pool.Exec(ctx, `INSERT INTO worker_heartbeats (worker_id, role, version, started_at, seen_at, info) VALUES ($1,'worker',$2,$3,now(),$4)
		ON CONFLICT (worker_id) DO UPDATE SET seen_at=now(), info=$4`, rt.Owner, Version, rt.startedAt, info)
}

// Keep the final storage guard for restart, while immediately retiring this
// process from live status and active job counts. A crash still ages out.
func (rt *Runtime) stopHeartbeat(ctx context.Context) {
	if _, err := rt.Pool.Exec(ctx, `UPDATE worker_heartbeats SET info=info||'{"stopped":true}'::jsonb WHERE worker_id=$1`, rt.Owner); err != nil {
		slog.Warn("worker stop heartbeat", "err", err)
	}
}

type periodic struct {
	name    string
	every   time.Duration
	spec    jobs.Spec
	enabled func() bool
}

func checkSpec() jobs.Spec {
	return jobs.Spec{Kind: "check_links", Lane: jobs.LaneCheck, DedupeKey: "check_links", MaxAttempts: 2}
}

func (rt *Runtime) periodics() []periodic {
	always := func() bool { return true }
	return []periodic{
		{"saved_matches", time.Minute, jobs.Spec{Kind: "saved_matches", Lane: jobs.LaneMaintenance, DedupeKey: "saved_matches"}, always},
		{"ingest_staged", time.Minute, jobs.Spec{Kind: "ingest_staged", Lane: jobs.LaneBackground, Priority: stagingPriority, DedupeKey: "ingest_staged"}, always},
		{"check_links", 15 * time.Second, checkSpec(), always},
		{"retention", time.Hour, jobs.Spec{Kind: "retention", Lane: jobs.LaneMaintenance, DedupeKey: "retention", MaxAttempts: 2}, always},
		{"backup", 15 * time.Minute, jobs.Spec{Kind: "backup", Lane: jobs.LaneMaintenance, DedupeKey: "backup", MaxAttempts: 1}, always},
	}
}

// applySettings pushes admin-editable settings into long-lived components.
func (rt *Runtime) applySettings(ctx context.Context) settings.Settings {
	s := rt.Settings.Get(ctx)
	rt.Pipeline.SetOptions(ingest.Options{AutoPublish: s.AutoPublish, HideAdult: s.HideAdult})
	proxy, mode := s.ProxyURL, s.ProxyMode
	if proxy == "" {
		proxy = rt.Cfg.FetchProxy
	}
	if mode == "" {
		mode = fetch.ProxyAll
	}
	if err := rt.Fetch.SetProxy(proxy, mode); err != nil {
		slog.Warn("proxy setting ignored", "err", err)
	}
	return s
}

// Drain collected data ahead of newly due discovery jobs. A broad feed
// backlog must not leave verified metadata waiting behind another crawl.
const stagingPriority = 20

func (rt *Runtime) scheduleTick(ctx context.Context) error {
	st := rt.applySettings(ctx)
	if n, err := jobs.Reap(ctx, rt.Pool); err == nil && n > 0 {
		rt.Event(ctx, "warn", "lease_reaped", "", fmt.Sprintf("%d expired job leases returned to queue", n), nil)
	}
	return pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		var leader bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, schedulerLockID).Scan(&leader); err != nil || !leader {
			return err
		}
		// Due sources -> discover jobs (dedupe prevents double dispatch). Paused globally -> none.
		var batch *int
		if time.Now().Unix() < rt.recoveryUntil.Load() {
			n := 4
			batch = &n
		}
		rows, err := tx.Query(ctx, `SELECT id, kind, interval_seconds, backfill_enabled AND NOT backfill_done AND next_backfill_at <= now(),
				next_run_at <= now(), backfill_interval_seconds
			FROM sources WHERE enabled AND kind <> 'search' AND NOT $1 AND (cooldown_until IS NULL OR cooldown_until <= now())
			AND (next_run_at <= now() OR (backfill_enabled AND NOT backfill_done AND next_backfill_at <= now())) ORDER BY next_run_at,id LIMIT $2`, st.CollectionPaused || rt.diskPaused.Load() || (rt.Desktop && st.DesktopNetworkPaused), batch)
		if err != nil {
			return err
		}
		type due struct {
			id, kind              string
			interval, bfInterval  int
			backfill, incremental bool
		}
		var dues []due
		for rows.Next() {
			var d due
			if err := rows.Scan(&d.id, &d.kind, &d.interval, &d.backfill, &d.incremental, &d.bfInterval); err != nil {
				rows.Close()
				return err
			}
			dues = append(dues, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range dues {
			if d.incremental {
				lane := jobs.LaneBackground
				priority := 10
				// DHT samples have a short useful lifetime. Keep the same
				// per-source intervals, dedupe, cooldown and manual priority.
				if d.kind == "native_dht" {
					if !sources.NativeDHTEnabled() {
						continue
					}
					lane = jobs.LaneDHT
					priority = 15
				}
				if _, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "discover", Lane: lane, Priority: priority,
					Payload: map[string]string{"source_id": d.id, "mode": "incremental"}, DedupeKey: "discover:" + d.id + ":incremental", MaxAttempts: 4}); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE sources SET next_run_at = now() + interval_seconds * interval '1 second' WHERE id=$1`, d.id); err != nil {
					return err
				}
			}
			if d.backfill {
				if _, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "discover", Lane: jobs.LaneBackground, Priority: 1,
					Payload: map[string]string{"source_id": d.id, "mode": "backfill"}, DedupeKey: "discover:" + d.id + ":backfill", MaxAttempts: 4}); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE sources SET next_backfill_at = now() + backfill_interval_seconds * interval '1 second' WHERE id=$1`, d.id); err != nil {
					return err
				}
			}
		}
		// Durable periodic maintenance.
		for _, p := range rt.periodics() {
			if !p.enabled() || (st.CollectionPaused && laneCollects(p.spec.Lane)) || rt.blocked(p.spec.Lane) || (rt.diskPaused.Load() && p.name == "backup") || (p.name == "check_links" && (!st.LinkCheckEnabled || (rt.Desktop && st.DesktopNetworkPaused))) {
				continue
			}
			key := "schedule:" + p.name
			tag, err := tx.Exec(ctx, `INSERT INTO integration_state (key, state, updated_at) VALUES ($1, jsonb_build_object('next_at', now() + $2 * interval '1 second'), now())
				ON CONFLICT (key) DO UPDATE SET state = jsonb_build_object('next_at', now() + $2 * interval '1 second'), updated_at=now()
				WHERE (integration_state.state->>'next_at')::timestamptz <= now()`, key, int(p.every.Seconds()))
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				// Normal discovery enqueues ingestion in its own transaction.
				// This periodic job only recovers leftover staged items.
				if p.name == "ingest_staged" {
					var pending bool
					if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staged_items WHERE state='pending')`).Scan(&pending); err != nil {
						return err
					}
					if !pending {
						continue
					}
				}
				if _, _, err := jobs.Enqueue(ctx, tx, p.spec); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
