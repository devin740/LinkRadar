package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/dht"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/linkcheck"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/sources"
)

func (s *Server) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/login", s.handleLoginForm)
	mux.HandleFunc("POST /admin/login", s.handleLogin)
	mux.HandleFunc("POST /admin/logout", s.handleLogout)
	a := s.requireAdmin
	mux.HandleFunc("GET /admin/saved", a(s.adminSaved))
	mux.HandleFunc("POST /admin/saved", a(s.adminSaved))
	mux.HandleFunc("GET /admin", a(s.adminDashboard))
	mux.HandleFunc("GET /admin/sources", a(s.adminSources))
	mux.HandleFunc("GET /admin/seed-progress", a(s.recentSeeds))
	mux.HandleFunc("GET /admin/sources/{id}", a(s.adminSource))
	mux.HandleFunc("POST /admin/sources/{id}", a(s.adminSourceUpdate))
	mux.HandleFunc("POST /admin/sources/{id}/action", a(s.adminSourceAction))
	mux.HandleFunc("GET /admin/jobs", a(s.adminJobs))
	mux.HandleFunc("POST /admin/jobs/{id}/action", a(s.adminJobAction))
	mux.HandleFunc("GET /admin/runs/{id}", a(s.adminRun))
	mux.HandleFunc("POST /admin/staged/retry", a(s.adminStagedRetry))
	mux.HandleFunc("GET /admin/resources", a(s.adminResources))
	mux.HandleFunc("GET /admin/resources/{id}", a(s.adminResource))
	mux.HandleFunc("POST /admin/resources/{id}", a(s.adminResourceUpdate))
	mux.HandleFunc("POST /admin/resources/{id}/split", a(s.adminResourceSplit))
	mux.HandleFunc("POST /admin/resources/bulk", a(s.adminResourcesBulk))
	mux.HandleFunc("POST /admin/links/{id}", a(s.adminLinkUpdate))
	mux.HandleFunc("GET /admin/categories", a(s.adminCategories))
	mux.HandleFunc("POST /admin/categories", a(s.adminCategoriesUpdate))
	mux.HandleFunc("GET /admin/integrations", a(s.adminIntegrations))
	mux.HandleFunc("GET /admin/settings", a(s.adminSettings))
	mux.HandleFunc("POST /admin/settings", a(s.adminSettingsUpdate))
	mux.HandleFunc("GET /admin/samples/{id}", a(s.adminSample))
	mux.HandleFunc("GET /admin/events", a(s.adminEvents))
	mux.HandleFunc("GET /admin/api/overview", a(s.adminOverviewAPI))
	mux.HandleFunc("POST /admin/sources", a(s.adminSourceCreate))
	mux.HandleFunc("GET /admin/sites", a(s.adminSites))
	mux.HandleFunc("GET /admin/add-site", a(s.addSite))
	mux.HandleFunc("POST /admin/add-site", a(s.addSite))
	mux.HandleFunc("GET /admin/collect", a(s.adminCollect))
	mux.HandleFunc("GET /admin/collect/reasons", a(s.adminDirectoryReasons))
	mux.HandleFunc("GET /admin/registry", a(s.adminRegistry))
	mux.HandleFunc("POST /admin/collect", a(s.adminCollectUpdate))
	mux.HandleFunc("GET /admin/password", a(s.adminPasswordForm))
	mux.HandleFunc("POST /admin/password", a(s.adminPasswordUpdate))
	mux.HandleFunc("GET /admin/backups", a(s.adminBackups))
	mux.HandleFunc("POST /admin/backups", a(s.adminBackupsUpdate))
	mux.HandleFunc("GET /admin/backups/{name}", a(s.adminBackupDownload))
	mux.HandleFunc("POST /admin/sites", a(s.adminSitesUpdate))
}

func redirectFlash(w http.ResponseWriter, r *http.Request, path, msg string) {
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		http.Error(w, "invalid redirect", http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("flash", msg)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (s *Server) event(ctx context.Context, kind, source, msg string, data any) {
	b, _ := json.Marshal(data)
	if data == nil {
		b = []byte("{}")
	}
	_, _ = s.Pool.Exec(ctx, `INSERT INTO events (level, kind, source_id, message, data) VALUES ('info',$1,$2,$3,$4)`, kind, source, msg, b)
}

// ---------------- dashboard & statistics ----------------

type WindowStats struct {
	Label                                                     string
	Runs, RunsFailed, Candidates, Created, Updated, Unchanged int
	Rejected, IngestFailed, NewLinks                          int
	AvgSeconds                                                float64
}

func (s *Server) windowStats(ctx context.Context, label string, d time.Duration) WindowStats {
	st := WindowStats{Label: label}
	_ = s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status IN ('failed','timeout')),
		coalesce(sum((stats->>'candidates')::int),0), coalesce(sum((stats->>'created')::int),0), coalesce(sum((stats->>'updated')::int),0),
		coalesce(sum((stats->>'unchanged')::int),0), coalesce(sum((stats->>'rejected')::int),0), coalesce(sum((stats->>'ingest_failed')::int),0),
		coalesce(sum((stats->>'new_links')::int),0), coalesce(avg(extract(epoch FROM finished_at-started_at)),0)
		FROM crawl_runs WHERE started_at > now() - $1 * interval '1 second'`, int(d.Seconds())).
		Scan(&st.Runs, &st.RunsFailed, &st.Candidates, &st.Created, &st.Updated, &st.Unchanged, &st.Rejected, &st.IngestFailed, &st.NewLinks, &st.AvgSeconds)
	return st
}

func (s *Server) queueCounts(ctx context.Context) map[string]int {
	out := map[string]int{}
	rows, err := s.Pool.Query(ctx, `SELECT state, count(*) FROM jobs GROUP BY state`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		_ = rows.Scan(&k, &n)
		out[k] = n
	}
	return out
}

type WorkerRow struct {
	ID, Role, Version string
	Started, Seen     time.Time
	Alive             bool
	Info              map[string]any
}

func (s *Server) workers(ctx context.Context) []WorkerRow {
	rows, err := s.Pool.Query(ctx, `SELECT worker_id, role, version, started_at, seen_at, seen_at > now() - interval '1 minute' AND NOT info @> '{"stopped":true}', info FROM worker_heartbeats ORDER BY seen_at DESC LIMIT 20`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []WorkerRow
	for rows.Next() {
		var wr WorkerRow
		var info []byte
		_ = rows.Scan(&wr.ID, &wr.Role, &wr.Version, &wr.Started, &wr.Seen, &wr.Alive, &info)
		_ = json.Unmarshal(info, &wr.Info)
		out = append(out, wr)
	}
	return out
}

type EventRow struct {
	ResourceID string
	ID         int64
	Level      string
	Kind       string
	Source     string
	Message    string
	Created    time.Time
}

func (s *Server) recentEvents(ctx context.Context, n int) []EventRow {
	rows, err := s.Pool.Query(ctx, `SELECT id, level, kind, source_id, message, created_at FROM events ORDER BY id DESC LIMIT $1`, n)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		_ = rows.Scan(&e.ID, &e.Level, &e.Kind, &e.Source, &e.Message, &e.Created)
		out = append(out, e)
	}
	return out
}

// ---------------- sources ----------------

type SourceRow struct {
	sources.Source
	Status, LastError, LastErrorKind    string
	BackfillDone                        bool
	ConsecutiveFailures                 int
	CooldownUntil, LastRun, LastSuccess *time.Time
	NextRun, NextBackfill               time.Time
	BackfillInterval                    int
	LastYield                           map[string]any
	ConfigText                          string
	Yield7d                             struct{ Runs, Candidates, Created int }
}

func (s *Server) loadSources(ctx context.Context, id string, p *workspacePaging) ([]SourceRow, error) {
	q := `SELECT id, kind, name, base_url, capabilities, config, enabled, interval_seconds, backfill_enabled, backfill_interval_seconds, request_interval_ms,
		max_concurrency, page_budget, item_budget, timeout_seconds, max_retries, cooldown_seconds, status, last_error, last_error_kind, backfill_done,
		consecutive_failures, cooldown_until, last_run_at, last_success_at, next_run_at, next_backfill_at, last_yield FROM sources`
	args := []any{}
	if id != "" {
		q += ` WHERE id=$1`
		args = append(args, id)
	}
	if p != nil {
		const where = ` WHERE ($1='' OR strpos(lower(id||' '||name||' '||kind),lower($1))>0) AND ($2='' OR enabled=($2='enabled'))`
		var total int
		if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM sources"+where, p.Query, p.State).Scan(&total); err != nil {
			return nil, err
		}
		off, _ := p.bounds(total)
		q += where + " ORDER BY id LIMIT $3 OFFSET $4"
		args = []any{p.Query, p.State, p.Size, off}
	} else {
		q += " ORDER BY id"
	}
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []SourceRow
	for rows.Next() {
		var sr SourceRow
		var yield []byte
		if err := rows.Scan(&sr.ID, &sr.Kind, &sr.Name, &sr.BaseURL, &sr.Capabilities, &sr.Config, &sr.Enabled, &sr.IntervalSeconds, &sr.BackfillEnabled,
			&sr.BackfillInterval, &sr.RequestIntervalMS, &sr.MaxConcurrency, &sr.PageBudget, &sr.ItemBudget, &sr.TimeoutSeconds, &sr.MaxRetries, &sr.CooldownSeconds,
			&sr.Status, &sr.LastError, &sr.LastErrorKind, &sr.BackfillDone, &sr.ConsecutiveFailures, &sr.CooldownUntil, &sr.LastRun, &sr.LastSuccess,
			&sr.NextRun, &sr.NextBackfill, &yield); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(yield, &sr.LastYield)
		var pretty any
		_ = json.Unmarshal(sr.Config, &pretty)
		b, _ := json.MarshalIndent(pretty, "", "  ")
		sr.ConfigText = string(b)
		if isNative(ctx) && sr.ID == "webcrawl" {
			var limits crawler.DesktopLimits
			_ = json.Unmarshal(sr.Config, &limits)
			limits = limits.Effective(sr.PageBudget, sr.MaxConcurrency)
			sr.PageBudget, sr.MaxConcurrency = limits.Pages, limits.Workers
		}
		out = append(out, sr)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	indexes := make(map[string]int, len(out))
	ids := make([]string, len(out))
	for i := range out {
		ids[i] = out[i].ID
		indexes[out[i].ID] = i
	}
	totals, err := s.Pool.Query(ctx, `SELECT source_id,count(*),coalesce(sum((stats->>'candidates')::int),0),coalesce(sum((stats->>'created')::int),0)
 FROM crawl_runs WHERE source_id=ANY($1) AND started_at > now()-interval '7 days' GROUP BY source_id`, ids)
	if err != nil {
		return nil, err
	}
	defer totals.Close()
	for totals.Next() {
		var key string
		var runs, candidates, created int
		if err := totals.Scan(&key, &runs, &candidates, &created); err != nil {
			return nil, err
		}
		y := &out[indexes[key]].Yield7d
		y.Runs, y.Candidates, y.Created = runs, candidates, created
	}
	return out, totals.Err()
}

func (s *Server) adminSources(w http.ResponseWriter, r *http.Request) {
	paging := workbenchPaging(r)
	list, err := s.loadSources(r.Context(), "", paging)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	health := map[string]metrics.SourceHealth{}
	if o := s.loadOverview(s.st(r.Context()).CollectionPaused, false); o != nil {
		for _, h := range o.Sources {
			health[h.ID] = h
		}
	}
	s.render(w, r, "admin_sources", "来源", map[string]any{"Seeds": s.seedProgress(r, false), "Paging": paging, "Diagnostics": s.diagnostics(r.Context()), "List": list, "Health": health})
}

type RunRow struct {
	ID         int64
	JobID      *int64
	SourceID   string
	Mode       string
	Status     string
	ZeroReason string
	Stats      map[string]any
	Error      string
	Started    time.Time
	Finished   *time.Time
}

func (s *Server) runs(ctx context.Context, sourceID string, limit int) []RunRow {
	rows, err := s.Pool.Query(ctx, `SELECT id, job_id, source_id, mode, status, zero_reason, stats, error, started_at, finished_at FROM crawl_runs
		WHERE ($1='' OR source_id=$1) ORDER BY id DESC LIMIT $2`, sourceID, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []RunRow
	for rows.Next() {
		var rr RunRow
		var st []byte
		_ = rows.Scan(&rr.ID, &rr.JobID, &rr.SourceID, &rr.Mode, &rr.Status, &rr.ZeroReason, &st, &rr.Error, &rr.Started, &rr.Finished)
		_ = json.Unmarshal(st, &rr.Stats)
		out = append(out, rr)
	}
	return out
}

func (s *Server) adminSource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := s.loadSources(ctx, r.PathValue("id"), nil)
	if err != nil || len(list) == 0 {
		s.notFound(w, r)
		return
	}
	cursors := map[string]any{}
	rows, _ := s.Pool.Query(ctx, `SELECT lane, cursor, lease_owner, lease_until FROM source_cursors WHERE source_id=$1`, list[0].ID)
	for rows != nil && rows.Next() {
		var lane, owner string
		var cur []byte
		var until *time.Time
		_ = rows.Scan(&lane, &cur, &owner, &until)
		var c any
		_ = json.Unmarshal(cur, &c)
		cursors[lane] = map[string]any{"cursor": c, "lease_owner": owner, "lease_until": until}
	}
	if rows != nil {
		rows.Close()
	}
	type sample struct {
		ID       int64
		URL      string
		Status   int
		Reason   string
		Captured time.Time
	}
	var samples []sample
	srows, _ := s.Pool.Query(ctx, `SELECT id, url, status_code, reason, captured_at FROM raw_samples WHERE source_id=$1 ORDER BY id DESC LIMIT 10`, list[0].ID)
	for srows != nil && srows.Next() {
		var sm sample
		_ = srows.Scan(&sm.ID, &sm.URL, &sm.Status, &sm.Reason, &sm.Captured)
		samples = append(samples, sm)
	}
	if srows != nil {
		srows.Close()
	}
	var itemStats struct{ Total, OK, NoLinks, Failed int }
	_ = s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE fetch_state='ok'), count(*) FILTER (WHERE fetch_state='no_links'), count(*) FILTER (WHERE fetch_state='failed')
		FROM source_items WHERE source_id=$1`, list[0].ID).Scan(&itemStats.Total, &itemStats.OK, &itemStats.NoLinks, &itemStats.Failed)
	cj, _ := json.MarshalIndent(cursors, "", "  ")
	s.render(w, r, "admin_source", list[0].Name, map[string]any{"Source": list[0], "Runs": s.runs(ctx, list[0].ID, 30), "Cursors": string(cj), "Samples": samples, "Items": itemStats})
}

func (s *Server) adminSourceUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	cfg := strings.TrimSpace(r.FormValue("config"))
	var js any
	if err := json.Unmarshal([]byte(cfg), &js); err != nil {
		rejectFlash(w, r, "/admin/sources/"+id, "配置不是合法 JSON："+err.Error())
		return
	}
	num := func(k string, def, lo, hi int) int {
		n := atoiDefault(r.FormValue(k), def)
		if n < lo {
			n = lo
		}
		if n > hi {
			n = hi
		}
		return n
	}
	minInterval := 60
	spacing := num("request_interval_ms", 2000, 200, 600000)
	pages, items, timeout := num("page_budget", 3, 1, 20000), num("item_budget", 30, 0, 2000), num("timeout_seconds", 20, 3, 300)
	workers := num("max_concurrency", 1, 1, 64)
	if id == "webcrawl" && isNative(ctx) {
		workers = num("max_concurrency", 4, 1, 32)
		pages = num("page_budget", 120, 1, 3000)
		var opts map[string]any
		if e := json.Unmarshal([]byte(cfg), &opts); e != nil || opts == nil {
			http.Error(w, "invalid config", 400)
			return
		}
		opts["desktop_pages"], opts["desktop_workers"] = pages, workers
		raw, _ := json.Marshal(opts)
		cfg = string(raw)
	}
	if id == "native-dht" {
		minInterval = 10
		spacing = num("request_interval_ms", 50, dht.MinSpacingMS, 600000)
		pages, items, timeout = num("page_budget", 24, 1, dht.MaxSamplers), num("item_budget", 96, 1, dht.MaxLookups), num("timeout_seconds", 30, 5, 120)
	}
	_, err := s.Pool.Exec(ctx, `UPDATE sources SET name=$2, enabled=$3, interval_seconds=$4, backfill_enabled=$5, backfill_interval_seconds=$6,
		request_interval_ms=$7, page_budget=$8, item_budget=$9, timeout_seconds=$10, max_retries=$11, cooldown_seconds=$12, max_concurrency=$13, config=CASE WHEN $15 THEN config||$14::jsonb ELSE $14::jsonb END, updated_at=now()
		WHERE id=$1`, id, strings.TrimSpace(r.FormValue("name")), r.FormValue("enabled") == "on", num("interval_seconds", 1800, minInterval, 7*86400),
		r.FormValue("backfill_enabled") == "on", num("backfill_interval_seconds", 3600, 60, 7*86400), spacing,
		pages, items, timeout, num("max_retries", 3, 0, 10),
		num("cooldown_seconds", 900, 60, 86400), workers, cfg, ctx.Value(workbenchDevice{}) != nil)
	if err != nil {
		rejectFlash(w, r, "/admin/sources/"+id, "保存失败："+err.Error())
		return
	}
	s.event(ctx, "source_updated", id, "管理员修改了来源配置", map[string]string{"by": adminName(r)})
	redirectFlash(w, r, "/admin/sources/"+id, "已保存")
}

func adminName(r *http.Request) string {
	if device, ok := r.Context().Value(workbenchDevice{}).(string); ok {
		return "device:" + device
	}
	if a, ok := r.Context().Value(adminKey{}).(*adminCtx); ok {
		return a.Username
	}
	return ""
}

func (s *Server) adminSourceAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	back := "/admin/sources/" + id
	var msg string
	var err error
	switch r.FormValue("action") {
	case "run", "backfill":
		mode := "incremental"
		if r.FormValue("action") == "backfill" {
			mode = "backfill"
		}
		var created bool
		lane := jobs.LaneBackground
		var kind string
		if err = s.Pool.QueryRow(ctx, "select kind from sources where id=$1", id).Scan(&kind); err != nil {
			break
		}
		if kind == "native_dht" {
			if !sources.NativeDHTEnabled() {
				err = errors.New("DHT 未启用")
				break
			}
			lane = jobs.LaneDHT
		}
		_, created, err = jobs.Enqueue(ctx, s.Pool, jobs.Spec{Kind: "discover", Lane: lane, Priority: 50,
			Payload: map[string]string{"source_id": id, "mode": mode}, DedupeKey: "discover:" + id + ":" + mode, MaxAttempts: 2})
		msg = "已加入队列"
		if !created {
			msg = "该来源已有同类任务在排队或运行"
		}
	case "pause":
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=false, updated_at=now() WHERE id=$1`, id)
		msg = "已暂停"
	case "resume":
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=true, cooldown_until=NULL, consecutive_failures=0, status='idle', next_run_at=now(), updated_at=now() WHERE id=$1`, id)
		msg = "已恢复，将在下一个调度周期运行"
	case "clear_cooldown":
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET cooldown_until=NULL, consecutive_failures=0, status='idle', next_run_at=now() WHERE id=$1`, id)
		msg = "已解除冷却"
	case "reset_backfill":
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET backfill_done=false, next_backfill_at=now() WHERE id=$1`, id)
		if err == nil {
			_, err = s.Pool.Exec(ctx, `UPDATE source_cursors SET cursor='{}' WHERE source_id=$1 AND lane='backfill' AND (lease_until IS NULL OR lease_until < now())`, id)
		}
		msg = "历史回补将从头开始"
	default:
		rejectFlash(w, r, back, "未知操作")
		return
	}
	if err != nil {
		rejectFlash(w, r, back, "操作失败："+err.Error())
		return
	} else {
		s.event(ctx, "source_action", id, fmt.Sprintf("管理员操作 %s：%s", r.FormValue("action"), msg), map[string]string{"by": adminName(r)})
	}
	redirectFlash(w, r, back, msg)
}

// ---------------- jobs / runs ----------------

type JobRow struct {
	ID          int64
	Kind, Lane  string
	Priority    int
	Payload     string
	State       string
	Attempts    int
	MaxAttempts int
	RunAfter    time.Time
	LeaseOwner  string
	LeaseUntil  *time.Time
	LastError   string
	Result      string
	Created     time.Time
	Finished    *time.Time
}

func (s *Server) adminJobs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	state := r.URL.Query().Get("state")
	kind := r.URL.Query().Get("kind")
	rows, err := s.Pool.Query(ctx, `SELECT id, kind, lane, priority, payload::text, state, attempts, max_attempts, run_after, lease_owner, lease_until, last_error,
		coalesce(result::text,''), created_at, finished_at FROM jobs WHERE ($1='' OR state=$1) AND ($2='' OR kind=$2) ORDER BY id DESC LIMIT 200`, state, kind)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var list []JobRow
	for rows.Next() {
		var j JobRow
		_ = rows.Scan(&j.ID, &j.Kind, &j.Lane, &j.Priority, &j.Payload, &j.State, &j.Attempts, &j.MaxAttempts, &j.RunAfter, &j.LeaseOwner, &j.LeaseUntil, &j.LastError,
			&j.Result, &j.Created, &j.Finished)
		if len(j.Result) > 400 {
			j.Result = j.Result[:400] + "…"
		}
		list = append(list, j)
	}
	rows.Close()
	type staged struct {
		ID       int64
		Source   string
		ItemKey  string
		Attempts int
		Error    string
		Created  time.Time
	}
	var failed []staged
	frows, _ := s.Pool.Query(ctx, `SELECT id, source_id, item_key, attempts, last_error, created_at FROM staged_items WHERE state='failed' ORDER BY id DESC LIMIT 50`)
	for frows != nil && frows.Next() {
		var st staged
		_ = frows.Scan(&st.ID, &st.Source, &st.ItemKey, &st.Attempts, &st.Error, &st.Created)
		failed = append(failed, st)
	}
	if frows != nil {
		frows.Close()
	}
	s.render(w, r, "admin_jobs", "任务中心", map[string]any{"Jobs": list, "Counts": s.queueCounts(ctx), "State": state, "Kind": kind, "Runs": s.runs(ctx, "", 40), "Diagnostics": s.diagnostics(ctx), "FailedStaged": failed})
}

func (s *Server) adminJobAction(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var err error
	switch r.FormValue("action") {
	case "retry":
		err = jobs.Retry(r.Context(), s.Pool, id)
	case "cancel":
		err = jobs.Cancel(r.Context(), s.Pool, id)
	}
	msg := "已处理"
	if err != nil {
		rejectFlash(w, r, "/admin/jobs", err.Error())
		return
	}
	redirectFlash(w, r, "/admin/jobs", msg)
}

func (s *Server) adminStagedRetry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var n int64
	var ids []int64
	for _, value := range r.PostForm["id"] {
		id, e := strconv.ParseInt(value, 10, 64)
		if e != nil || id < 1 {
			http.Error(w, "无效条目", 400)
			return
		}
		ids = append(ids, id)
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE staged_items SET state='pending',attempts=0,next_attempt_at=now() WHERE state='failed' AND ($1::text='' OR source_id=$1) AND ($2::bigint[] IS NULL OR id=ANY($2))`, r.FormValue("source"), ids)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		if n != 0 {
			_, _, err = jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "ingest_staged", Lane: jobs.LaneBackground, Priority: 5, DedupeKey: "ingest_staged"})
		}
		return err
	})
	msg := fmt.Sprintf("已重新排队 %d 条", n)
	if err != nil {
		rejectFlash(w, r, "/admin/jobs", err.Error())
		return
	}
	redirectFlash(w, r, "/admin/jobs", msg)
}

func (s *Server) adminRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var rr RunRow
	var st []byte
	err := s.Pool.QueryRow(ctx, `SELECT id, job_id, source_id, mode, status, zero_reason, stats, error, started_at, finished_at FROM crawl_runs WHERE id=$1`, id).
		Scan(&rr.ID, &rr.JobID, &rr.SourceID, &rr.Mode, &rr.Status, &rr.ZeroReason, &st, &rr.Error, &rr.Started, &rr.Finished)
	if err != nil {
		s.notFound(w, r)
		return
	}
	_ = json.Unmarshal(st, &rr.Stats)
	type item struct {
		ID       int64
		ItemKey  string
		State    string
		Attempts int
		Error    string
		Result   map[string]any
		Title    string
	}
	var items []item
	rows, _ := s.Pool.Query(ctx, `SELECT id, item_key, state, attempts, last_error, coalesce(result,'{}'), payload->>'title' FROM staged_items WHERE run_id=$1 ORDER BY id LIMIT 300`, id)
	for rows != nil && rows.Next() {
		var it item
		var res []byte
		_ = rows.Scan(&it.ID, &it.ItemKey, &it.State, &it.Attempts, &it.Error, &res, &it.Title)
		_ = json.Unmarshal(res, &it.Result)
		items = append(items, it)
	}
	if rows != nil {
		rows.Close()
	}
	sj, _ := json.MarshalIndent(rr.Stats, "", "  ")
	s.render(w, r, "admin_run", fmt.Sprintf("运行 #%d", id), map[string]any{"Run": rr, "Items": items, "StatsJSON": string(sj)})
}

func (s *Server) adminSample(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var body []byte
	if err := s.Pool.QueryRow(r.Context(), `SELECT body FROM raw_samples WHERE id=$1`, id).Scan(&body); err != nil {
		s.notFound(w, r)
		return
	}
	// Served as plain text: the sample is untrusted HTML and must never render.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline")
	w.Write(body)
}

// ---------------- resources ----------------

func (s *Server) adminResources(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f := filterFromQuery(r.URL.Query())
	f.PerPage = pageSize(r, 48)
	st := r.URL.Query().Get("status")
	switch st {
	case "":
		f.Statuses = []string{"published", "pending", "hidden"}
	case "all":
		f.Statuses = []string{"published", "pending", "hidden", "deleted", "merged"}
	default:
		f.Statuses = []string{st}
	}
	if f.Sort == "" {
		f.Sort = "new"
	}
	l, err := s.list(ctx, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cats, _ := s.categoryCounts(ctx)
	s.render(w, r, "admin_resources", "资源管理", map[string]any{"Listing": l, "Categories": cats, "Status": st, "Providers": s.providers(ctx)})
}

type ClassRow struct {
	ID         int64
	Category   string
	Tags       []string
	Confidence float32
	Method     string
	Version    string
	Applied    bool
	Evidence   string
	Created    time.Time
}

type CheckRow struct {
	LinkID  int64
	State   string
	Reason  string
	Checker string
	Applied bool
	Checked time.Time
}

func (s *Server) adminResource(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, err := s.loadResource(ctx, id)
	if err != nil {
		s.notFound(w, r)
		return
	}
	var classes []ClassRow
	rows, _ := s.Pool.Query(ctx, `SELECT id, category, tags, confidence, method, version, applied, evidence::text, created_at FROM classifications WHERE resource_id=$1 ORDER BY id DESC LIMIT 20`, id)
	for rows != nil && rows.Next() {
		var c ClassRow
		_ = rows.Scan(&c.ID, &c.Category, &c.Tags, &c.Confidence, &c.Method, &c.Version, &c.Applied, &c.Evidence, &c.Created)
		var pretty any
		_ = json.Unmarshal([]byte(c.Evidence), &pretty)
		b, _ := json.MarshalIndent(pretty, "", "  ")
		c.Evidence = string(b)
		classes = append(classes, c)
	}
	if rows != nil {
		rows.Close()
	}
	var checks []CheckRow
	crows, _ := s.Pool.Query(ctx, `SELECT c.link_id, c.state, c.reason, c.checker, c.applied, c.checked_at FROM check_records c JOIN resource_links l ON l.id=c.link_id
		WHERE l.resource_id=$1 ORDER BY c.id DESC LIMIT 30`, id)
	for crows != nil && crows.Next() {
		var c CheckRow
		_ = crows.Scan(&c.LinkID, &c.State, &c.Reason, &c.Checker, &c.Applied, &c.Checked)
		checks = append(checks, c)
	}
	if crows != nil {
		crows.Close()
	}
	cats, _ := s.categoryCounts(ctx)
	// Why is it (not) public?
	why := map[string]string{"published": "已发布", "pending": "等待人工审核（LR_AUTO_PUBLISH=false）", "hidden": "已隐藏", "deleted": "已删除（链接已加入抑制列表）", "merged": "已合并到其他资源"}[v.Status]
	if v.StatusReason != "" {
		why += "：" + map[string]string{"suppressed_link": "包含被抑制（曾被删除/隐藏）的链接", "adult_content": "上游分类为成人内容，默认不公开",
			"awaiting_review": "等待审核", "manual": "管理员操作"}[v.StatusReason]
	}
	metaJSON, _ := json.MarshalIndent(v.Meta, "", "  ")
	s.render(w, r, "admin_resource", v.Title, map[string]any{"R": v, "Classes": classes, "Checks": checks, "Categories": cats, "Why": why, "MetaJSON": string(metaJSON)})
}

var reTag = regexp.MustCompile(`^[\p{L}\p{N} ._+-]{1,20}$`)

func parseTags(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
		t = strings.TrimSpace(t)
		if t != "" && reTag.MatchString(t) && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func (s *Server) adminResourceUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	back := fmt.Sprintf("/admin/resources/%d", id)
	action := r.FormValue("action")
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		switch action {
		case "edit":
			title := strings.TrimSpace(r.FormValue("title"))
			if title == "" {
				return errors.New("标题不能为空")
			}
			var locks []string
			for _, f := range []string{"title", "description", "category", "tags", "status"} {
				if r.FormValue("lock_"+f) == "on" {
					locks = append(locks, f)
				}
			}
			// Manually edited fields are locked automatically.
			var oldTitle, oldDesc, oldCat string
			var oldTags []string
			if err := tx.QueryRow(ctx, `SELECT title, description, category, tags FROM resources WHERE id=$1`, id).Scan(&oldTitle, &oldDesc, &oldCat, &oldTags); err != nil {
				return err
			}
			desc := r.FormValue("description")
			cat := r.FormValue("category")
			tags := parseTags(r.FormValue("tags"))
			addLock := func(f string) {
				for _, l := range locks {
					if l == f {
						return
					}
				}
				locks = append(locks, f)
			}
			if title != oldTitle {
				addLock("title")
			}
			if desc != oldDesc {
				addLock("description")
			}
			if cat != oldCat {
				addLock("category")
				if _, err := tx.Exec(ctx, `INSERT INTO classifications (resource_id, category, tags, confidence, method, version, input_hash, evidence)
					VALUES ($1,$2,$3,1,'manual','manual','', jsonb_build_object('by',$4::text))`, id, cat, tags, adminName(r)); err != nil {
					return err
				}
			}
			if strings.Join(tags, ",") != strings.Join(oldTags, ",") {
				addLock("tags")
			}
			if locks == nil {
				locks = []string{}
			}
			if _, err := tx.Exec(ctx, `UPDATE resources SET title=$2, description=$3, category=$4, category_confidence=CASE WHEN category<>$4 THEN 1 ELSE category_confidence END,
				tags=$5, manual_locks=$6, content_updated_at=now(), updated_at=now() WHERE id=$1`, id, title, desc, cat, tags, locks); err != nil {
				return err
			}
			return ingest.UpdateSearchVector(ctx, tx, id)
		case "publish", "hide", "delete":
			status := map[string]string{"publish": "published", "hide": "hidden", "delete": "deleted"}[action]
			if _, err := tx.Exec(ctx, `UPDATE resources SET status=$2, status_reason='manual', manual_locks = CASE WHEN 'status' = ANY(manual_locks) THEN manual_locks ELSE array_append(manual_locks,'status') END,
				updated_at=now() WHERE id=$1`, id, status); err != nil {
				return err
			}
			if action == "delete" || action == "hide" {
				// Suppress the links so re-discovery never republishes them.
				if _, err := tx.Exec(ctx, `INSERT INTO suppressions (provider, identity, reason, created_by) SELECT provider, identity, $2, $3 FROM resource_links WHERE resource_id=$1
					ON CONFLICT DO NOTHING`, id, "admin_"+action, adminName(r)); err != nil {
					return err
				}
			}
			if action == "publish" {
				if _, err := tx.Exec(ctx, `DELETE FROM suppressions s USING resource_links l WHERE l.resource_id=$1 AND s.provider=l.provider AND s.identity=l.identity`, id); err != nil {
					return err
				}
			}
			return nil
		case "unlock":
			_, err := tx.Exec(ctx, `UPDATE resources SET manual_locks='{}' WHERE id=$1`, id)
			return err
		case "reclassify":
			_, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]any{"ids": []int64{id}}})
			return err
		case "merge":
			target, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("target")), 10, 64)
			if err != nil || target == id {
				return errors.New("请输入另一个资源 ID 作为合并目标")
			}
			return mergeResources(ctx, tx, []int64{id}, target)
		}
		return errors.New("未知操作")
	})
	if err != nil {
		rejectFlash(w, r, back, "失败："+err.Error())
		return
	}
	s.event(ctx, "resource_"+action, "", fmt.Sprintf("管理员 %s 对资源 #%d 执行 %s", adminName(r), id, action), nil)
	if action == "merge" {
		back = "/admin/resources/" + r.FormValue("target")
	}
	redirectFlash(w, r, back, "已完成")
}

// mergeResources moves all links of ids into target and marks ids as merged.
func mergeResources(ctx context.Context, tx pgx.Tx, ids []int64, target int64) error {
	var st string
	if err := tx.QueryRow(ctx, `SELECT status FROM resources WHERE id=$1 FOR UPDATE`, target).Scan(&st); err != nil {
		return fmt.Errorf("目标资源不存在")
	}
	if st == "merged" {
		return errors.New("目标资源本身已被合并")
	}
	for _, id := range ids {
		if id == target {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE resource_links SET resource_id=$2, updated_at=now() WHERE resource_id=$1`, id, target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE resources SET status='merged', merged_into=$2, status_reason='manual',
			manual_locks = array_append(array_remove(manual_locks,'status'),'status'), updated_at=now() WHERE id=$1`, id, target); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE resources SET content_updated_at=now(), updated_at=now() WHERE id=$1`, target); err != nil {
		return err
	}
	for _, rid := range append(ids, target) {
		if err := ingest.UpdateSearchVector(ctx, tx, rid); err != nil {
			return err
		}
	}
	_, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]any{"ids": []int64{target}}})
	return err
}

func (s *Server) adminResourceSplit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = r.ParseForm()
	var linkIDs []int64
	for _, v := range r.Form["link"] {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			linkIDs = append(linkIDs, n)
		}
	}
	title := strings.TrimSpace(r.FormValue("title"))
	var newID int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if len(linkIDs) == 0 || title == "" {
			return errors.New("请选择要拆分的链接并填写新标题")
		}
		var remaining int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM resource_links WHERE resource_id=$1 AND NOT (id = ANY($2))`, id, linkIDs).Scan(&remaining); err != nil {
			return err
		}
		if remaining == 0 {
			return errors.New("原资源至少保留一个链接")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO resources (title, description, category, status, manual_locks, origin_source, origin_key, meta)
			SELECT $2, '', category, status, '{title}', 'split', $1::bigint::text || ':' || extract(epoch FROM now())::text, '{}' FROM resources WHERE id=$1 RETURNING id`, id, title).Scan(&newID); err != nil {
			return err
		}
		if tag, err := tx.Exec(ctx, `UPDATE resource_links SET resource_id=$1 WHERE resource_id=$2 AND id=ANY($3)`, newID, id, linkIDs); err != nil {
			return err
		} else if tag.RowsAffected() != int64(len(linkIDs)) {
			return errors.New("链接已变化")
		}
		if err := ingest.UpdateSearchVector(ctx, tx, id); err != nil {
			return err
		}
		if err := ingest.UpdateSearchVector(ctx, tx, newID); err != nil {
			return err
		}
		_, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]any{"ids": []int64{newID, id}}})
		return err
	})
	if err != nil {
		rejectFlash(w, r, fmt.Sprintf("/admin/resources/%d", id), "拆分失败："+err.Error())
		return
	}
	redirectFlash(w, r, fmt.Sprintf("/admin/resources/%d", newID), "已拆分为新资源")
}

func (s *Server) adminResourcesBulk(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	var ids []int64
	for _, v := range r.Form["id"] {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, n)
		}
	}
	back := "/admin/resources"
	if ref := r.FormValue("back"); strings.HasPrefix(ref, "/admin/resources") {
		back = ref
	}
	if len(ids) == 0 {
		rejectFlash(w, r, back, "未选择资源")
		return
	}
	action := r.FormValue("action")
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		switch action {
		case "category":
			cat := r.FormValue("category")
			if _, err := tx.Exec(ctx, `UPDATE resources SET category=$2, category_confidence=1, manual_locks = CASE WHEN 'category'=ANY(manual_locks) THEN manual_locks ELSE array_append(manual_locks,'category') END,
				updated_at=now() WHERE id = ANY($1)`, ids, cat); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO classifications (resource_id, category, confidence, method, version, input_hash, evidence)
				SELECT unnest($1::bigint[]), $2, 1, 'manual', 'manual', '', jsonb_build_object('by',$3::text,'bulk',true)`, ids, cat, adminName(r))
			return err
		case "hide", "publish":
			st := map[string]string{"hide": "hidden", "publish": "published"}[action]
			if _, err := tx.Exec(ctx, `UPDATE resources SET status=$2, status_reason='manual', manual_locks = CASE WHEN 'status'=ANY(manual_locks) THEN manual_locks ELSE array_append(manual_locks,'status') END
				WHERE id = ANY($1) AND status <> 'merged'`, ids, st); err != nil {
				return err
			}
			if action == "hide" {
				_, err := tx.Exec(ctx, `INSERT INTO suppressions (provider, identity, reason, created_by) SELECT provider, identity, 'admin_hide', $2 FROM resource_links WHERE resource_id = ANY($1) ON CONFLICT DO NOTHING`, ids, adminName(r))
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM suppressions s USING resource_links l WHERE l.resource_id = ANY($1) AND s.provider=l.provider AND s.identity=l.identity`, ids)
			return err
		case "recheck":
			return s.requestChecks(ctx, tx, ids, 0)
		case "reclassify":
			_, _, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]any{"ids": ids}})
			return err
		case "merge":
			return mergeResources(ctx, tx, ids[1:], ids[0])
		}
		return errors.New("未知操作")
	})
	msg := fmt.Sprintf("已对 %d 个资源执行操作", len(ids))
	if err != nil {
		rejectFlash(w, r, back, "失败："+err.Error())
		return
	} else {
		s.event(ctx, "bulk_"+action, "", fmt.Sprintf("管理员 %s 批量 %s %d 个资源", adminName(r), action, len(ids)), map[string]any{"ids": ids})
	}
	redirectFlash(w, r, back, msg)
}

func (s *Server) adminLinkUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var resID int64
	if err := s.Pool.QueryRow(ctx, `SELECT resource_id FROM resource_links WHERE id=$1`, id).Scan(&resID); err != nil {
		s.notFound(w, r)
		return
	}
	back := fmt.Sprintf("/admin/resources/%d", resID)
	var err error
	switch r.FormValue("action") {
	case "code":
		code := strings.TrimSpace(r.FormValue("code"))
		if code != "" && !regexp.MustCompile(`^[A-Za-z0-9]{3,12}$`).MatchString(code) {
			rejectFlash(w, r, back, "提取码格式无效")
			return
		}
		src := "manual"
		if code == "" {
			src = ""
		}
		_, err = s.Pool.Exec(ctx, `UPDATE resource_links SET share_code=$2, code_source=$3, updated_at=now() WHERE id=$1`, id, code, src)
	case "recheck":
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return s.requestChecks(ctx, tx, []int64{resID}, id) })
	case "hide":
		_, err = s.Pool.Exec(ctx, `WITH l AS (UPDATE resource_links SET status='hidden' WHERE id=$1 RETURNING provider, identity)
			INSERT INTO suppressions (provider, identity, reason, created_by) SELECT provider, identity, 'admin_hide_link', $2 FROM l ON CONFLICT DO NOTHING`, id, adminName(r))
	case "show":
		_, err = s.Pool.Exec(ctx, `WITH l AS (UPDATE resource_links SET status='active' WHERE id=$1 RETURNING provider, identity)
			DELETE FROM suppressions s USING l WHERE s.provider=l.provider AND s.identity=l.identity`, id)
	}
	msg := "已保存"
	if err != nil {
		rejectFlash(w, r, back, "失败："+err.Error())
		return
	}
	redirectFlash(w, r, back, msg)
}

// ---------------- categories & rules ----------------

type RuleRow struct {
	ID       int
	Category string
	Kind     string
	Pattern  string
	Weight   float32
	Enabled  bool
	Note     string
}

func (s *Server) adminCategories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cats, _ := s.categoryCounts(ctx)
	paging := workbenchPaging(r)
	q := `SELECT id, category, kind, pattern, weight, enabled, note FROM classification_rules`
	var args []any
	const order = ` ORDER BY category,kind,weight DESC,pattern,id`
	if paging != nil {
		const where = ` WHERE ($1='' OR strpos(lower(category||' '||kind||' '||pattern||' '||coalesce(note,'')),lower($1))>0) AND ($2='' OR enabled=($2='enabled'))`
		var count int
		if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM classification_rules"+where, paging.Query, paging.State).Scan(&count); err != nil {
			s.fail(w, r, err)
			return
		}
		off, _ := paging.bounds(count)
		args = []any{paging.Query, paging.State, paging.Size, off}
		q += where + order + " LIMIT $3 OFFSET $4"
	} else {
		q += order
	}
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var rules []RuleRow
	for rows.Next() {
		var rr RuleRow
		_ = rows.Scan(&rr.ID, &rr.Category, &rr.Kind, &rr.Pattern, &rr.Weight, &rr.Enabled, &rr.Note)
		rules = append(rules, rr)
	}
	rows.Close()
	s.render(w, r, "admin_categories", "分类与规则", map[string]any{"Paging": paging, "Categories": cats, "Rules": rules, "Version": s.Pipeline.Engine().Version()})
}

var reSlug = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,30}$`)

func (s *Server) adminCategoriesUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var err error
	msg := "已保存"
	switch r.FormValue("action") {
	case "add_category":
		slug, name := strings.TrimSpace(r.FormValue("slug")), strings.TrimSpace(r.FormValue("name"))
		if !reSlug.MatchString(slug) || name == "" {
			err = errors.New("slug 需为小写字母开头的 2-31 位字母数字")
			break
		}
		var parent any
		if p := r.FormValue("parent"); p != "" && p != slug {
			var pp *string
			if e := s.Pool.QueryRow(ctx, `SELECT parent FROM categories WHERE slug=$1`, p).Scan(&pp); e != nil || pp != nil {
				err = errors.New("上级分类必须是已存在的大类（只支持两级）")
				break
			}
			var kids int
			_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM categories WHERE parent=$1`, slug).Scan(&kids)
			if kids > 0 {
				err = errors.New("该分类下已有子分类，不能再设为子分类")
				break
			}
			parent = p
		}
		_, err = s.Pool.Exec(ctx, `INSERT INTO categories (slug, name, sort, parent) VALUES ($1,$2,$3,$4) ON CONFLICT (slug) DO UPDATE SET name=$2, sort=$3, parent=$4`,
			slug, name, atoiDefault(r.FormValue("sort"), 100), parent)
	case "delete_category":
		slug := r.FormValue("slug")
		if slug == "uncategorized" {
			err = errors.New("未分类不能删除")
			break
		}
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE resources SET category=coalesce((SELECT parent FROM categories WHERE slug=$1),'uncategorized'),
				category_confidence=CASE WHEN (SELECT parent FROM categories WHERE slug=$1) IS NULL THEN 0 ELSE category_confidence END WHERE category=$1`, slug); err != nil {
				return err
			}
			var kids int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM categories WHERE parent=$1`, slug).Scan(&kids); err != nil {
				return err
			}
			if kids > 0 {
				return errors.New("请先删除该大类下的子分类")
			}
			_, err := tx.Exec(ctx, `DELETE FROM categories WHERE slug=$1`, slug)
			return err
		})
	case "add_rule":
		kind := r.FormValue("kind")
		pattern := strings.TrimSpace(r.FormValue("pattern"))
		weight, _ := strconv.ParseFloat(r.FormValue("weight"), 64)
		if pattern == "" || weight <= 0 || weight > 2 {
			err = errors.New("规则内容不能为空，权重需在 0-2 之间")
			break
		}
		if strings.HasPrefix(pattern, "re:") {
			if _, e := regexp.Compile(strings.TrimPrefix(pattern, "re:")); e != nil {
				err = fmt.Errorf("正则无效：%v", e)
				break
			}
		}
		_, err = s.Pool.Exec(ctx, `INSERT INTO classification_rules (category, kind, pattern, weight, note) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (category, kind, pattern) DO UPDATE SET weight=$4, enabled=true, note=$5`, r.FormValue("category"), kind, pattern, weight, r.FormValue("note"))
	case "toggle_rule":
		_, err = s.Pool.Exec(ctx, `UPDATE classification_rules SET enabled = NOT enabled WHERE id=$1`, atoiDefault(r.FormValue("id"), 0))
	case "delete_rule":
		_, err = s.Pool.Exec(ctx, `DELETE FROM classification_rules WHERE id=$1`, atoiDefault(r.FormValue("id"), 0))
	case "reclassify_all":
		_, _, err = jobs.Enqueue(ctx, s.Pool, jobs.Spec{Kind: "reclassify", Lane: jobs.LaneMaintenance, Payload: map[string]int64{"after_id": 0}, DedupeKey: "reclassify_all"})
		msg = "已排队：按新规则重新分类（人工锁定的分类保持不变）"
	}
	if err != nil {
		rejectFlash(w, r, "/admin/categories", "失败："+err.Error())
		return
	} else {
		switch r.FormValue("action") {
		case "add_category", "delete_category":
			// Category edits change form options. A stale tree would show a
			// successful save but refuse to let the admin use the new category.
			s.invalidateCategoryTree()
		}
		_ = s.Pipeline.ReloadRules(ctx)
		s.event(ctx, "rules_changed", "", "管理员修改分类/规则："+r.FormValue("action"), map[string]string{"by": adminName(r)})
	}
	redirectFlash(w, r, "/admin/categories", msg)
}

// ---------------- integrations ----------------

type Health struct {
	Name   string
	OK     bool
	Status string
	Detail string
}

func (s *Server) adminIntegrations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var hs []Health
	// database
	var ver string
	var size string
	err := s.Pool.QueryRow(ctx, `SELECT version(), pg_size_pretty(pg_database_size(current_database()))`).Scan(&ver, &size)
	hs = append(hs, Health{Name: "PostgreSQL", OK: err == nil, Status: map[bool]string{true: "可用", false: "不可用"}[err == nil], Detail: ver + " · 数据库大小 " + size})
	// workers
	alive := 0
	ws := s.workers(ctx)
	for _, wk := range ws {
		if wk.Alive {
			alive++
		}
	}
	hs = append(hs, Health{Name: "Worker / 调度器", OK: alive > 0, Status: fmt.Sprintf("%d 个存活", alive), Detail: "心跳 1 分钟内视为存活；队列与任务状态见任务中心"})
	q := s.queueCounts(ctx)
	var overdue int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE state='queued' AND run_after < now() - interval '10 minutes'`).Scan(&overdue)
	hs = append(hs, Health{Name: "任务队列（PostgreSQL）", OK: overdue < 50, Status: fmt.Sprintf("排队 %d · 运行 %d · 死信 %d", q["queued"], q["running"], q["dead"]),
		Detail: fmt.Sprintf("超过 10 分钟未被领取的就绪任务：%d", overdue)})
	// built-in aggregate search engines and link checker
	var eOn, eAll, eOK int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE enabled), count(*), count(*) FILTER (WHERE enabled AND status='ok') FROM sources WHERE kind='search'`).Scan(&eOn, &eAll, &eOK)
	hs = append(hs, Health{Name: "网盘聚合搜索", OK: eOK > 0, Status: fmt.Sprintf("启用 %d / %d 个搜索引擎，%d 个最近正常", eOn, eAll, eOK),
		Detail: "每个引擎对应一个外部网站，在「来源」页单独启用/停用并查看运行记录"})
	hs = append(hs, Health{Name: "链接有效性检查", OK: true, Status: "内置", Detail: "百度、夸克、阿里、UC、天翼、123；其他平台显示“不支持检查”"})
	states := map[string]string{}
	rows, _ := s.Pool.Query(ctx, `SELECT key, state::text FROM integration_state WHERE key NOT LIKE 'schedule:%' ORDER BY key`)
	for rows != nil && rows.Next() {
		var k, v string
		_ = rows.Scan(&k, &v)
		states[k] = v
	}
	if rows != nil {
		rows.Close()
	}
	var hosts []map[string]any
	hrows, _ := s.Pool.Query(ctx, `SELECT host, next_at, blocked_until, block_reason FROM host_throttle WHERE blocked_until > now() ORDER BY blocked_until DESC LIMIT 30`)
	for hrows != nil && hrows.Next() {
		var h, reason string
		var next time.Time
		var until *time.Time
		_ = hrows.Scan(&h, &next, &until, &reason)
		hosts = append(hosts, map[string]any{"Host": h, "Until": until, "Reason": reason})
	}
	if hrows != nil {
		hrows.Close()
	}
	s.render(w, r, "admin_integrations", "集成状态", map[string]any{"Health": hs, "Workers": ws, "States": states, "Blocked": hosts})
}

var _ = linkid.Magnet

func (s *Server) requestChecks(ctx context.Context, tx pgx.Tx, resources []int64, id int64) error {
	if !s.st(ctx).LinkCheckEnabled {
		return errors.New("链接检查已关闭")
	}
	var providers []string
	for k := range linkcheck.Supported {
		providers = append(providers, k)
	}
	tag, err := tx.Exec(ctx, `UPDATE resource_links SET manual_check_at=coalesce(manual_check_at,now()),check_due_at=now() WHERE resource_id=ANY($1) AND ($2::bigint=0 OR id=$2) AND status='active' AND provider=ANY($3) AND manual_check_at IS NULL`, resources, id, providers)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("目标不支持检查、已隐藏或已排队")
	}
	_, _, err = jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "check_links", Lane: jobs.LaneCheck, Priority: 10, DedupeKey: "check_links:manual", MaxAttempts: 2})
	return err
}

func (s *Server) diagnostics(ctx context.Context) string {
	data := cached(s, "core-diagnostics", time.Minute, func(ctx context.Context) (string, error) {
		var payload string
		err := s.Pool.QueryRow(ctx, "select jsonb_pretty(payload) from core_diagnostics").Scan(&payload)
		return payload, err
	})
	if data == "" {
		return "统计暂不可用"
	}
	return data
}
