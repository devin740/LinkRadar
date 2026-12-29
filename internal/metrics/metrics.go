// Package metrics computes dashboard and status data from the database. Every number is a
// real count over a stated window; nothing is estimated or invented.
package metrics

import (
	"context"
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/linkid"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Health levels (status palette, always shown with icon + label).
const (
	Good     = "good"
	Warning  = "warning"
	Serious  = "serious"
	Critical = "critical"
	Idle     = "idle"
)

type HourPoint struct {
	Repositories int       `json:"repositories"`
	Start        time.Time `json:"start"`
	Created      int       `json:"created"`
	Updated      int       `json:"updated"`
}

type NamedCount struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type SourceHealth struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	Enabled     bool       `json:"enabled"`
	Status      string     `json:"status"`
	Level       string     `json:"level"`
	LevelText   string     `json:"level_text"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	LastRun     *time.Time `json:"last_run,omitempty"`
	NextRun     *time.Time `json:"next_run,omitempty"`
	Cooldown    *time.Time `json:"cooldown_until,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	ErrorKind   string     `json:"error_kind,omitempty"`
	Interval    int        `json:"interval_seconds"`
	Runs24h     int        `json:"runs_24h"`
	OK24h       int        `json:"ok_24h"`
	Partial24h  int        `json:"partial_24h"`
	Failed24h   int        `json:"failed_24h"`
	Created24h  int        `json:"created_24h"`
	Daily7d     []int      `json:"daily_created_7d"` // oldest -> newest
	Resources   int        `json:"resources"`
}

type Worker struct {
	ID      string    `json:"id"`
	Alive   bool      `json:"alive"`
	Started time.Time `json:"started"`
	Seen    time.Time `json:"seen"`
}

// WorkerStatus is cheap to refresh independently of inventory aggregates.
type WorkerStatus struct {
	Rows       []Worker
	Alive      int
	DiskPaused bool
}

func ReadWorkers(ctx context.Context, p *pgxpool.Pool) (*WorkerStatus, error) {
	rows, err := p.Query(ctx, `SELECT worker_id, seen_at > now() - interval '1 minute' AND NOT info @> '{"stopped":true}',
	started_at,seen_at,coalesce(info->>'disk_paused','false')='true' FROM worker_heartbeats ORDER BY seen_at DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	status := &WorkerStatus{}
	for rows.Next() {
		var w Worker
		var paused bool
		if err := rows.Scan(&w.ID, &w.Alive, &w.Started, &w.Seen, &paused); err != nil {
			return nil, err
		}
		if w.Alive {
			status.Alive++
			status.DiskPaused = status.DiskPaused || paused
		}
		status.Rows = append(status.Rows, w)
	}
	return status, rows.Err()
}

// WithWorkers never mutates a snapshot shared by other requests.
func (o Overview) WithWorkers(w *WorkerStatus) *Overview {
	o.Workers, o.WorkersAlive, o.DiskPaused = w.Rows, w.Alive, w.DiskPaused
	o.summarizeHealth()
	return &o
}

// Stale identifies a previous generation served while the library is recounted.
func (o *Overview) Stale() bool {
	return time.Since(o.GeneratedAt) > 90*time.Second
}

type Overview struct {
	Engines       Engines `json:"engines"`
	frontier      *frontierTotals
	GeneratedAt   time.Time      `json:"generated_at"`
	Level         string         `json:"level"`
	LevelText     string         `json:"level_text"`
	Resources     int            `json:"resources"`
	Repositories  int            `json:"repositories"`
	Links         int            `json:"links"`
	New24h        int            `json:"new_24h"`
	Updated24h    int            `json:"updated_24h"`
	NewPrev24h    int            `json:"new_prev_24h"`
	Runs24h       int            `json:"runs_24h"`
	RunsFailed24h int            `json:"runs_failed_24h"`
	LastRun       *time.Time     `json:"last_run,omitempty"`
	SourcesTotal  int            `json:"sources_enabled"`
	SourcesOK     int            `json:"sources_ok"`
	DiskPaused    bool           `json:"disk_paused"`
	WorkersAlive  int            `json:"workers_alive"`
	Paused        bool           `json:"paused"`
	Uncategorized int            `json:"uncategorized"`
	Queue         map[string]int `json:"queue"`
	OldestQueued  float64        `json:"oldest_ready_seconds"`
	Hourly        []HourPoint    `json:"hourly"`
	Daily30       []int          `json:"daily_created_30d"`
	Providers     []NamedCount   `json:"providers"`
	Categories    []NamedCount   `json:"categories"`
	CheckStates   []NamedCount   `json:"check_states"`
	Sources       []SourceHealth `json:"sources"`
	// websites the whole-web crawler reached, and those that supplied resources (7 days)
	DiscoveredSites int          `json:"discovered_sites"`
	PendingSites    int          `json:"pending_sites"`
	WebSites        int          `json:"web_sites"`
	PagesHour       int          `json:"pages_hour"` // pages the crawler read in the last hour
	PagesDay        int          `json:"pages_day"`
	CrawlQueue      int          `json:"crawl_queue"`
	Assessed        int          `json:"assessed"`
	ValidCount      int          `json:"valid_count"`
	Eligible        int          `json:"eligible"`
	Coverage        int          `json:"coverage"`
	LastCheck       *time.Time   `json:"last_check"`
	LinkValidPct    int          `json:"link_valid_pct"` // valid share of assessed active non-magnet links (-1: none checked)
	Detail          *Detail      `json:"-"`              // set by pages that show the extended status
	ResourceSites   int          `json:"resource_sites"`
	SiteSources     []NamedCount `json:"site_sources"`
	Workers         []Worker     `json:"workers"`
	ChecksValid7d   int          `json:"checks_valid_7d"`
	Checks7d        int          `json:"checks_7d"`
	Searches24h     int          `json:"searches_24h"`
}

var checkNames = map[string]string{"unchecked": "未检查", "valid": "有效", "invalid": "已失效", "needs_code": "需要提取码",
	"needs_login": "需要登录", "restricted": "访问受限", "unknown": "暂时未知", "unsupported": "不支持检查"}

var levelText = map[string]string{Good: "正常", Warning: "部分降级", Serious: "异常", Critical: "停止", Idle: "未启用"}

type Collector struct {
	detail  detailCache
	pool    *pgxpool.Pool
	refresh sync.Mutex
	mu      sync.Mutex
	last    *Overview
	at      time.Time
}

func New(pool *pgxpool.Pool) *Collector { return &Collector{pool: pool} }

// Overview returns cached data (at most 10 s old).
func (c *Collector) Overview(ctx context.Context, paused bool) (*Overview, error) {
	// Detail readers can reuse a published snapshot while a slow scan runs.
	c.refresh.Lock()
	defer c.refresh.Unlock()
	c.mu.Lock()
	last, at := c.last, c.at
	c.mu.Unlock()
	if last != nil && time.Since(at) < 10*time.Second && last.Paused == paused {
		return last, nil
	}
	o, err := c.compute(ctx, paused)
	if err != nil {
		// The web cache already retains the last good value on error.
		// Returning it as fresh here would reset its TTL on every timeout.
		return nil, err
	}
	c.mu.Lock()
	c.last, c.at = o, time.Now()
	c.mu.Unlock()
	return o, nil
}

type inventoryReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Keep the public inventories on a single MVCC snapshot during imports.
// Do not hold the transaction open for worker or system telemetry.
func (c *Collector) inventory(ctx context.Context, o *Overview) error {
	return pgx.BeginTxFunc(ctx, c.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(p pgx.Tx) error {
		if err := resourceTotals(ctx, p, o); err != nil {
			return err
		}
		o.Links = 0
		rows, err := p.Query(ctx, `SELECT l.provider, count(*),count(*) FILTER(WHERE l.created_at>$1::timestamptz-interval '24 hours') FROM resource_links l JOIN resources r ON r.id=l.resource_id
		WHERE r.status='published' AND l.status='active' GROUP BY 1 ORDER BY 2 DESC`, o.GeneratedAt)
		if err != nil {
			return err
		}
		{
			for rows.Next() {
				var n NamedCount
				var recent int
				if err = rows.Scan(&n.Key, &n.Count, &recent); err != nil {
					rows.Close()
					return err
				}
				o.Engines.LinksDay += recent
				n.Name = linkid.ProviderNames[n.Key]
				if n.Name == "" {
					n.Name = n.Key
				}
				o.Links += n.Count
				o.Providers = append(o.Providers, n)
			}
			rows.Close()
		}

		if err = rows.Err(); err != nil {
			return err
		}
		if err := p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='pending'), count(*) FILTER (WHERE status='ok'), count(*) FILTER (WHERE status='ok' AND resource_pages > 0) FROM sites`).Scan(&o.DiscoveredSites, &o.PendingSites, &o.WebSites, &o.ResourceSites); err != nil {
			return err
		}
		if f, err := frontier(ctx, p); err == nil {
			o.frontier = f
			o.PagesHour, o.PagesDay, o.CrawlQueue = f.hour, f.day, f.queued
		}
		return engines(ctx, p, o)

	})
}

func (c *Collector) compute(ctx context.Context, paused bool) (*Overview, error) {
	o := &Overview{GeneratedAt: time.Now().UTC(), Queue: map[string]int{}, Paused: paused}
	p := c.pool
	if err := c.inventory(ctx, o); err != nil {
		return nil, err
	}
	_ = p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status IN ('failed','timeout')), max(finished_at)
		FROM crawl_runs WHERE started_at > now() - interval '24 hours'`).Scan(&o.Runs24h, &o.RunsFailed24h, &o.LastRun)
	if o.LastRun == nil {
		_ = p.QueryRow(ctx, `SELECT max(finished_at) FROM crawl_runs`).Scan(&o.LastRun)
	}
	_ = p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='valid'), count(*) FROM check_records WHERE checked_at > now() - interval '7 days' AND applied`).Scan(&o.ChecksValid7d, &o.Checks7d)
	_ = p.QueryRow(ctx, `SELECT coalesce(submissions,0) FROM search_window`).Scan(&o.Searches24h)

	now := o.GeneratedAt.Truncate(time.Hour)
	rows, err := p.Query(ctx, `SELECT date_trunc('hour', content_updated_at) h, count(*) FROM resources
		WHERE content_updated_at > now() - interval '48 hours' AND content_updated_at > created_at + interval '1 minute' AND status='published' GROUP BY 1`)
	if err == nil {
		for rows.Next() {
			var h time.Time
			var n int
			_ = rows.Scan(&h, &n)
			if i := 47 - int(now.Sub(h.UTC()).Hours()); i >= 0 && i < 48 {
				o.Hourly[i].Updated = n
			}
		}
		rows.Close()
	}
	rows, err = p.Query(ctx, `SELECT check_state, count(*),max(checked_at) FROM resource_links WHERE status='active' AND provider <> 'magnet' AND check_state <> 'unsupported' GROUP BY 1 ORDER BY 2 DESC`)
	if err == nil {
		for rows.Next() {
			var n NamedCount
			var at *time.Time
			if err := rows.Scan(&n.Key, &n.Count, &at); err != nil {
				return nil, err
			}
			if at != nil && (o.LastCheck == nil || at.After(*o.LastCheck)) {
				o.LastCheck = at
			}
			o.Eligible += n.Count
			n.Name = checkNames[n.Key]
			o.CheckStates = append(o.CheckStates, n)
		}
		rows.Close()
	}
	rows, err = p.Query(ctx, `SELECT state, count(*) FROM jobs GROUP BY 1`)
	if err == nil {
		for rows.Next() {
			var k string
			var n int
			_ = rows.Scan(&k, &n)
			o.Queue[k] = n
		}
		rows.Close()
	}
	_ = p.QueryRow(ctx, `SELECT coalesce(extract(epoch FROM now() - min(run_after)),0) FROM jobs WHERE state='queued' AND run_after <= now()`).Scan(&o.OldestQueued)

	if workers, err := ReadWorkers(ctx, p); err == nil {
		o.Workers, o.WorkersAlive, o.DiskPaused = workers.Rows, workers.Alive, workers.DiskPaused
	}
	o.LinkValidPct = -1
	{
		valid, checked := 0, 0
		for _, c := range o.CheckStates {
			switch c.Key {
			case "valid":
				valid += c.Count
				checked += c.Count
			case "invalid", "needs_code":
				checked += c.Count
			}
		}
		if checked > 0 {
			o.LinkValidPct = valid * 100 / checked
			o.Assessed, o.ValidCount = checked, valid
			o.Coverage = checked * 100 / o.Eligible
		}
	}
	if rows, err := p.Query(ctx, `SELECT substr(origin_source, 5), count(*) FROM resources
		WHERE origin_source LIKE 'web:%' AND created_at > now() - interval '7 days' AND status='published'
		GROUP BY 1 ORDER BY 2 DESC LIMIT 15`); err == nil {
		for rows.Next() {
			var n NamedCount
			if rows.Scan(&n.Key, &n.Count) == nil {
				n.Name = n.Key
				o.SiteSources = append(o.SiteSources, n)
			}
		}
		rows.Close()
	}
	o.Sources, err = c.sources(ctx)
	if err != nil {
		return nil, err
	}
	o.summarizeHealth()
	return o, nil
}

// Health describes the last completed attempt for each enabled source.
// A partial run is useful, but it must not be counted as a healthy source.
func (o *Overview) summarizeHealth() {
	o.SourcesOK, o.SourcesTotal = 0, 0
	serious, waiting := 0, 0
	for _, s := range o.Sources {
		if !s.Enabled {
			continue
		}
		o.SourcesTotal++
		switch s.Level {
		case Good:
			o.SourcesOK++
		case Critical, Serious:
			serious++
		case Idle:
			waiting++
		}
	}
	switch {
	case o.DiskPaused:
		o.Level, o.LevelText = Critical, "采集已暂停，请检查存储空间。"
	case o.WorkersAlive == 0:
		o.Level, o.LevelText = Critical, "采集已停止"
	case o.Paused:
		o.Level, o.LevelText = Warning, "采集已暂停"
	case o.SourcesTotal == 0:
		o.Level, o.LevelText = Idle, "未启用来源"
	case serious*2 > o.SourcesTotal:
		o.Level, o.LevelText = Serious, "采集异常"
	case o.SourcesOK+waiting < o.SourcesTotal:
		o.Level, o.LevelText = Warning, "部分来源降级"
	case waiting > 0:
		o.Level, o.LevelText = Idle, "等待首次运行"
	default:
		o.Level, o.LevelText = Good, "采集运行正常"
	}
}

// Keep all calendar charts on the same UTC+8 boundary as the language table.
var dashboardZone = time.FixedZone("UTC+8", 8*3600)

func dashboardDay(at time.Time) time.Time {
	t := at.In(dashboardZone)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, dashboardZone)
}

// Group once for lifetime totals and rolling windows.
// Older months form one bucket regardless of archive age.
func (c *Collector) resourceTotals(ctx context.Context, o *Overview) error {
	return resourceTotals(ctx, c.pool, o)
}
func resourceTotals(ctx context.Context, p inventoryReader, o *Overview) error {
	now := o.GeneratedAt
	hour, day := now.Truncate(time.Hour), dashboardDay(now)
	o.Hourly = make([]HourPoint, 48)
	o.Daily30 = make([]int, 30)
	for i := range o.Hourly {
		o.Hourly[i].Start = hour.Add(time.Duration(i-47) * time.Hour)
	}
	// Aggregate both inventories in one statement so totals, category tiles
	// and time windows describe the same snapshot, even during bulk imports.
	// The app store is a view of repositories. Sites are a separate inventory.
	rows, err := p.Query(ctx, `WITH buckets AS (
 SELECT CASE WHEN created_at >= $1::timestamptz-interval '720 hours'
 THEN date_trunc('hour',created_at,'UTC') END AS hour, category, is_repo,
 count(*) n, count(*) FILTER (WHERE created_at>$1-interval '24 hours') recent,
 count(*) FILTER (WHERE created_at>$1-interval '48 hours' AND created_at<=$1-interval '24 hours') prev,
 count(*) FILTER (WHERE content_updated_at>$1-interval '24 hours' AND created_at<=$1-interval '24 hours') updated
 FROM (SELECT created_at,content_updated_at,category,false AS is_repo FROM resources WHERE status='published'
 UNION ALL SELECT first_seen_at,NULL,'code',true FROM repos WHERE NOT is_fork) items
 GROUP BY 1,2,3)
 SELECT b.is_repo,b.hour,coalesce(p.slug,c.slug,b.category),coalesce(p.name,c.name,'代码'),n,recent,prev,updated
 FROM buckets b LEFT JOIN categories c ON c.slug=b.category
 LEFT JOIN categories p ON p.slug=c.parent`, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	counts := map[string]NamedCount{}
	for rows.Next() {
		var cat, name string
		var bucket *time.Time
		var total, new24, prev, updated int
		var isRepo bool
		if err := rows.Scan(&isRepo, &bucket, &cat, &name, &total, &new24, &prev, &updated); err != nil {
			return err
		}
		o.Resources += total
		o.New24h += new24
		o.NewPrev24h += prev
		o.Updated24h += updated
		counts[cat] = NamedCount{Key: cat, Name: name, Count: counts[cat].Count + total}
		if isRepo {
			o.Repositories += total
			o.Engines.Code.Day += new24
		}
		if cat == "uncategorized" {
			o.Uncategorized += total
		}
		if bucket != nil {
			if i := 47 - int(hour.Sub(*bucket)/time.Hour); i >= 0 && i < 48 {
				o.Hourly[i].Created += total
				if isRepo {
					o.Hourly[i].Repositories += total
				}
			}
			if i := 29 - int(day.Sub(dashboardDay(*bucket))/(24*time.Hour)); i >= 0 && i < 30 {
				o.Daily30[i] += total
			}
		}
	}
	for _, n := range counts {
		o.Categories = append(o.Categories, n)
	}
	sort.Slice(o.Categories, func(i, j int) bool {
		a, b := o.Categories[i], o.Categories[j]
		if a.Count == b.Count {
			return a.Key < b.Key
		}
		return a.Count > b.Count
	})
	return rows.Err()
}

func (c *Collector) sources(ctx context.Context) ([]SourceHealth, error) {
	rows, err := c.pool.Query(ctx, `SELECT s.id, s.name, s.kind, s.enabled, s.status, s.last_success_at, s.last_run_at, s.next_run_at, s.cooldown_until,
		s.last_error, s.last_error_kind, s.interval_seconds,
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours'),
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours' AND r.status IN ('completed','no_updates')),
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours' AND r.status='partial'),
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours' AND r.status IN ('failed','timeout')),
		coalesce(sum(coalesce((r.stats->>'created')::int,CASE WHEN s.kind='github' THEN (r.stats->>'new_items')::int END)) FILTER (WHERE r.started_at > now() - interval '24 hours'),0)
		FROM sources s LEFT JOIN crawl_runs r ON r.source_id=s.id AND r.started_at>now()-interval '24 hours' GROUP BY s.id ORDER BY s.enabled DESC,
			CASE s.kind WHEN 'webcrawl' THEN 0 WHEN 'netsearch' THEN 1 WHEN 'github' THEN 2 WHEN 'search' THEN 5 WHEN 'site' THEN 6 ELSE 7 END, s.id`)
	if err != nil {
		return nil, err
	}
	var out []SourceHealth
	for rows.Next() {
		var s SourceHealth
		if err := rows.Scan(&s.ID, &s.Name, &s.Kind, &s.Enabled, &s.Status, &s.LastSuccess, &s.LastRun, &s.NextRun, &s.Cooldown,
			&s.LastError, &s.ErrorKind, &s.Interval, &s.Runs24h, &s.OK24h, &s.Partial24h, &s.Failed24h, &s.Created24h); err != nil {
			rows.Close()
			return nil, err
		}
		s.Level = sourceLevel(s)
		s.LevelText = levelText[s.Level]
		if s.Enabled && s.Level == Idle {
			s.LevelText = "等待首次运行"
		}
		out = append(out, s)
	}
	rows.Close()
	// per-source 7-day series in one grouped query (there can be hundreds
	// of sources: feeds found by the crawler register themselves)
	idx := map[string]int{}
	for i := range out {
		idx[out[i].ID] = i
		out[i].Daily7d = make([]int, 7)
	}
	start := dashboardDay(time.Now()).AddDate(0, 0, -6)
	if rows, err := c.pool.Query(ctx, `SELECT source_id, date_trunc('day', started_at, 'Asia/Shanghai') d, coalesce(sum(coalesce((stats->>'created')::int,CASE WHEN source_id='github' THEN (stats->>'new_items')::int END)),0) FROM crawl_runs
		WHERE started_at >= $1 GROUP BY 1, 2`, start); err == nil {
		for rows.Next() {
			var id string
			var d time.Time
			var n int
			if rows.Scan(&id, &d, &n) != nil {
				continue
			}
			if i, ok := idx[id]; ok {
				if k := int(d.Sub(start).Hours() / 24); k >= 0 && k < 7 {
					out[i].Daily7d[k] += n
				}
			}
		}
		rows.Close()
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Enabled && !out[j].Enabled })
	return out, nil
}

func sourceLevel(s SourceHealth) string {
	if !s.Enabled {
		return Idle
	}
	if s.Cooldown != nil && s.Cooldown.After(time.Now()) {
		if s.LastSuccess == nil || time.Since(*s.LastSuccess) > 24*time.Hour {
			return Serious
		}
		return Warning
	}
	if s.Status == "error" {
		return Serious
	}
	if s.Status == "degraded" {
		return Warning
	}
	// No success within three intervals (min 2h) counts as degraded.
	window := time.Duration(max(s.Interval*3, 7200)) * time.Second
	if s.LastSuccess == nil {
		if s.LastRun == nil || (s.Status == "idle" && time.Since(*s.LastRun) < window) {
			return Idle // waiting for the first completed attempt
		}
		return Serious
	}
	if time.Since(*s.LastSuccess) > window {
		return Warning
	}
	return Good
}

// JSON renders the overview for APIs.
func (o *Overview) JSON() []byte {
	b, _ := json.Marshal(o)
	return b
}

// SourceResourceCounts is needed by the admin API only. Its all-time
// DISTINCT join must not block public pages or ordinary status polls.
func (c *Collector) SourceResourceCounts(ctx context.Context) (map[string]int, error) {
	rows, err := c.pool.Query(ctx, `SELECT split_part(o.source_id, ':', 1), count(DISTINCT l.resource_id) FROM link_occurrences o
		JOIN resource_links l ON l.id=o.link_id GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
