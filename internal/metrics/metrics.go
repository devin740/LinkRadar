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
	Start   time.Time `json:"start"`
	Created int       `json:"created"`
	Updated int       `json:"updated"`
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

type Overview struct {
	GeneratedAt   time.Time      `json:"generated_at"`
	Level         string         `json:"level"`
	LevelText     string         `json:"level_text"`
	Resources     int            `json:"resources"`
	Links         int            `json:"links"`
	New24h        int            `json:"new_24h"`
	Updated24h    int            `json:"updated_24h"`
	NewPrev24h    int            `json:"new_prev_24h"`
	Runs24h       int            `json:"runs_24h"`
	RunsFailed24h int            `json:"runs_failed_24h"`
	LastRun       *time.Time     `json:"last_run,omitempty"`
	SourcesTotal  int            `json:"sources_enabled"`
	SourcesOK     int            `json:"sources_ok"`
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
	LinkValidPct    int          `json:"link_valid_pct"` // valid share of checked netdisk links (-1: none checked)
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
	pool *pgxpool.Pool
	mu   sync.Mutex
	last *Overview
	at   time.Time
}

func New(pool *pgxpool.Pool) *Collector { return &Collector{pool: pool} }

// Overview returns cached data (at most 10 s old).
func (c *Collector) Overview(ctx context.Context, paused bool) (*Overview, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last != nil && time.Since(c.at) < 10*time.Second && c.last.Paused == paused {
		return c.last, nil
	}
	o, err := c.compute(ctx, paused)
	if err != nil {
		if c.last != nil {
			return c.last, nil
		}
		return nil, err
	}
	c.last, c.at = o, time.Now()
	return o, nil
}

func (c *Collector) compute(ctx context.Context, paused bool) (*Overview, error) {
	o := &Overview{GeneratedAt: time.Now().UTC(), Queue: map[string]int{}, Paused: paused}
	p := c.pool
	if err := p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='published'),
		count(*) FILTER (WHERE status='published' AND created_at > now() - interval '24 hours'),
		count(*) FILTER (WHERE status='published' AND created_at > now() - interval '48 hours' AND created_at <= now() - interval '24 hours'),
		count(*) FILTER (WHERE status='published' AND content_updated_at > now() - interval '24 hours' AND created_at <= now() - interval '24 hours'),
		count(*) FILTER (WHERE status='published' AND category='uncategorized')
		FROM resources`).Scan(&o.Resources, &o.New24h, &o.NewPrev24h, &o.Updated24h, &o.Uncategorized); err != nil {
		return nil, err
	}
	_ = p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status IN ('failed','timeout')), max(finished_at)
		FROM crawl_runs WHERE started_at > now() - interval '24 hours'`).Scan(&o.Runs24h, &o.RunsFailed24h, &o.LastRun)
	if o.LastRun == nil {
		_ = p.QueryRow(ctx, `SELECT max(finished_at) FROM crawl_runs`).Scan(&o.LastRun)
	}
	_ = p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE check_state='valid'), count(*) FROM check_records WHERE checked_at > now() - interval '7 days' AND applied`).Scan(&o.ChecksValid7d, &o.Checks7d)
	_ = p.QueryRow(ctx, `SELECT coalesce(sum(1),0) FROM search_queries WHERE last_at > now() - interval '24 hours'`).Scan(&o.Searches24h)

	// hourly created/updated, last 48h (oldest -> newest)
	o.Hourly = make([]HourPoint, 48)
	now := time.Now().UTC().Truncate(time.Hour)
	for i := range o.Hourly {
		o.Hourly[i].Start = now.Add(time.Duration(i-47) * time.Hour)
	}
	rows, err := p.Query(ctx, `SELECT date_trunc('hour', created_at) h, count(*) FROM resources
		WHERE created_at > now() - interval '48 hours' AND status='published' GROUP BY 1`)
	if err == nil {
		for rows.Next() {
			var h time.Time
			var n int
			_ = rows.Scan(&h, &n)
			if i := 47 - int(now.Sub(h.UTC()).Hours()); i >= 0 && i < 48 {
				o.Hourly[i].Created = n
			}
		}
		rows.Close()
	}
	rows, err = p.Query(ctx, `SELECT date_trunc('hour', content_updated_at) h, count(*) FROM resources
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
	o.Daily30 = c.daily(ctx, `SELECT date_trunc('day', created_at) d, count(*) FROM resources WHERE status='published' AND created_at > now() - interval '30 days' GROUP BY 1`, "", 30)

	o.Links = 0
	rows, err = p.Query(ctx, `SELECT l.provider, count(*) FROM resource_links l JOIN resources r ON r.id=l.resource_id
		WHERE r.status='published' AND l.status='active' GROUP BY 1 ORDER BY 2 DESC`)
	if err == nil {
		for rows.Next() {
			var n NamedCount
			_ = rows.Scan(&n.Key, &n.Count)
			n.Name = linkid.ProviderNames[n.Key]
			if n.Name == "" {
				n.Name = n.Key
			}
			o.Links += n.Count
			o.Providers = append(o.Providers, n)
		}
		rows.Close()
	}
	// grouped by top-level category (subcategories count toward their parent)
	rows, err = p.Query(ctx, `SELECT t.slug, t.name, count(r.id) FROM categories t
		LEFT JOIN categories c ON c.slug=t.slug OR c.parent=t.slug
		LEFT JOIN resources r ON r.category=c.slug AND r.status='published'
		WHERE t.parent IS NULL GROUP BY t.slug, t.name, t.sort ORDER BY 3 DESC, t.sort`)
	if err == nil {
		for rows.Next() {
			var n NamedCount
			_ = rows.Scan(&n.Key, &n.Name, &n.Count)
			o.Categories = append(o.Categories, n)
		}
		rows.Close()
	}
	rows, err = p.Query(ctx, `SELECT check_state, count(*) FROM resource_links WHERE status='active' AND provider <> 'magnet' GROUP BY 1 ORDER BY 2 DESC`)
	if err == nil {
		for rows.Next() {
			var n NamedCount
			_ = rows.Scan(&n.Key, &n.Count)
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

	rows, err = p.Query(ctx, `SELECT worker_id, seen_at > now() - interval '1 minute', started_at, seen_at FROM worker_heartbeats ORDER BY seen_at DESC LIMIT 10`)
	if err == nil {
		for rows.Next() {
			var w Worker
			_ = rows.Scan(&w.ID, &w.Alive, &w.Started, &w.Seen)
			if w.Alive {
				o.WorkersAlive++
			}
			o.Workers = append(o.Workers, w)
		}
		rows.Close()
	}
	_ = p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='pending'), count(*) FILTER (WHERE status='ok'), count(*) FILTER (WHERE status='ok' AND resource_pages > 0) FROM sites`).Scan(&o.DiscoveredSites, &o.PendingSites, &o.WebSites, &o.ResourceSites)
	_ = p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE fetched_at > now() - interval '1 hour'), count(*) FILTER (WHERE fetched_at > now() - interval '24 hours'),
		count(*) FILTER (WHERE state='queued') FROM crawl_frontier`).Scan(&o.PagesHour, &o.PagesDay, &o.CrawlQueue)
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
	for _, s := range o.Sources {
		if s.Enabled {
			o.SourcesTotal++
			if s.Level == Good {
				o.SourcesOK++
			}
		}
	}
	// overall level
	switch {
	case o.WorkersAlive == 0:
		o.Level = Critical
	case paused:
		o.Level = Warning
	case o.SourcesTotal > 0 && o.SourcesOK*2 < o.SourcesTotal:
		o.Level = Serious // most sources failing
	default:
		o.Level = Good
	}
	o.LevelText = map[string]string{Good: "采集运行正常", Warning: "部分来源降级", Serious: "采集异常", Critical: "采集已停止"}[o.Level]
	if paused && o.WorkersAlive > 0 {
		o.LevelText = "采集已暂停"
	}
	return o, nil
}

func (c *Collector) daily(ctx context.Context, q string, arg string, days int) []int {
	out := make([]int, days)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	var rows interface {
		Next() bool
		Scan(...any) error
		Close()
	}
	var err error
	if arg == "" {
		rows, err = c.pool.Query(ctx, q)
	} else {
		rows, err = c.pool.Query(ctx, q, arg)
	}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d time.Time
		var n int
		_ = rows.Scan(&d, &n)
		if i := days - 1 - int(today.Sub(d.UTC().Truncate(24*time.Hour)).Hours()/24); i >= 0 && i < days {
			out[i] = n
		}
	}
	return out
}

func (c *Collector) sources(ctx context.Context) ([]SourceHealth, error) {
	rows, err := c.pool.Query(ctx, `SELECT s.id, s.name, s.kind, s.enabled, s.status, s.last_success_at, s.last_run_at, s.next_run_at, s.cooldown_until,
		s.last_error, s.last_error_kind, s.interval_seconds,
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours'),
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours' AND r.status IN ('completed','no_updates')),
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours' AND r.status='partial'),
		count(r.id) FILTER (WHERE r.started_at > now() - interval '24 hours' AND r.status IN ('failed','timeout')),
		coalesce(sum((r.stats->>'created')::int) FILTER (WHERE r.started_at > now() - interval '24 hours'),0)
		FROM sources s LEFT JOIN crawl_runs r ON r.source_id=s.id GROUP BY s.id ORDER BY s.enabled DESC,
			CASE s.kind WHEN 'webcrawl' THEN 0 WHEN 'netsearch' THEN 1 WHEN 'github' THEN 2 WHEN 'federation_pull' THEN 3 WHEN 'federation_push' THEN 4 WHEN 'search' THEN 5 WHEN 'site' THEN 6 ELSE 7 END, s.id`)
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
		if s.Level == Warning { // occasional failures are normal for web sources; not shown as a state
			s.Level = Good
		}
		s.LevelText = levelText[s.Level]
		out = append(out, s)
	}
	rows.Close()
	// per-source 7-day series and resource counts in two grouped queries (there can be hundreds
	// of sources: feeds found by the crawler register themselves)
	idx := map[string]int{}
	for i := range out {
		idx[out[i].ID] = i
		out[i].Daily7d = make([]int, 7)
	}
	start := time.Now().In(time.Local).Truncate(24*time.Hour).AddDate(0, 0, -6)
	if rows, err := c.pool.Query(ctx, `SELECT source_id, date_trunc('day', started_at) d, coalesce(sum((stats->>'created')::int),0) FROM crawl_runs
		WHERE started_at > now() - interval '7 days' GROUP BY 1, 2`); err == nil {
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
	if rows, err := c.pool.Query(ctx, `SELECT split_part(o.source_id, ':', 1), count(DISTINCT l.resource_id) FROM link_occurrences o
		JOIN resource_links l ON l.id=o.link_id GROUP BY 1`); err == nil {
		for rows.Next() {
			var id string
			var n int
			if rows.Scan(&id, &n) == nil {
				if i, ok := idx[id]; ok {
					out[i].Resources += n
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
		if s.LastRun == nil {
			return Good // not run yet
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
