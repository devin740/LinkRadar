package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/sysstat"
)

// Activity is what the collector is doing right now, for the live panels on the home and
// status pages (polled every few seconds).
type Activity struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Fetches     []ActivityItem `json:"fetches"`   // pages the crawler just read
	Running     []ActivityItem `json:"running"`   // jobs in progress
	Runs        []ActivityItem `json:"runs"`      // recently finished collection runs
	NewItems    []ActivityItem `json:"new_items"` // newest resources
	PagesMin    int            `json:"pages_min"` // pages read in the last minute
	Pages5Min   int            `json:"pages_5min"`
	NewHour     int            `json:"new_hour"`
	Sys         SysSummary     `json:"sys"`
}

type ActivityItem struct {
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Sub    string    `json:"sub,omitempty"`
	Link   string    `json:"link,omitempty"`
	OK     bool      `json:"ok"`
	At     time.Time `json:"at"`
	fmt    string    // message template of Sub (translated per request)
	args   []any
	trText bool // Text is an interface string (translate), not data
}

// SysSummary is the host health in one line (worker's view; web's when no worker reports).
type SysSummary struct {
	Known         bool    `json:"known"`
	CPUPct        int     `json:"cpu_pct"`
	MemPct        int     `json:"mem_pct"`
	MemUsed       uint64  `json:"mem_used"`
	MemTotal      uint64  `json:"mem_total"`
	DiskPct       int     `json:"disk_pct"`
	DiskFree      uint64  `json:"disk_free"`
	DiskTotal     uint64  `json:"disk_total"`
	NetRx         float64 `json:"net_rx"`
	NetTx         float64 `json:"net_tx"`
	Uptime        float64 `json:"uptime"`
	DBSize        int64   `json:"db_size"`
	DiskLevel     string  `json:"disk_level"` // good | warning | critical
	Load1         float64 `json:"load1"`
	CPUs          int     `json:"cpus"`
	StoragePaused bool    `json:"storage_paused"`
	WorkerSeen    bool    `json:"worker_seen"`
}

func (s *Server) activity(ctx context.Context) Activity {
	key := "activity"
	if s.st(ctx).HideAdult {
		key += ":filtered"
	}
	return cached(s, key, 3*time.Second, func(ctx context.Context) (Activity, error) { return s.activityDB(ctx) })
}

func shortURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "—"
	}
	// Paths can contain share codes, bearer tokens and user identifiers.
	return strings.TrimPrefix(u.Hostname(), "www.")
}

var jobLabels = map[string]string{"discover": "采集", "online_search": "联网搜索", "check_links": "链接检查", "ingest_staged": "入库整理",
	"retention": "数据清理", "reclassify": "重新分类", "classify_model": "模型分类"}

func (s *Server) activityDB(ctx context.Context) (Activity, error) {
	searchHosts := s.searchHosts(ctx)
	a := Activity{GeneratedAt: time.Now().UTC()}
	// User pages have durable leases. Directory and curated workers expose
	// short host-only leases; never put page paths or query strings on the public feed.
	rows, err := s.Pool.Query(ctx, `SELECT raw,engine,started FROM (
     (SELECT url raw,'webcrawl' engine,lease_until-interval '5 minutes' started,0 position
      FROM crawl_frontier WHERE state='running' AND lease_until>now() ORDER BY lease_until DESC LIMIT 12)
     UNION ALL
     (SELECT 'https://'||host,engine,started_at,CASE engine WHEN 'webcrawl' THEN 1 ELSE 2 END
      FROM site_activity WHERE started_at>now()-CASE engine WHEN 'directory' THEN interval '1 minute' ELSE interval '5 minutes' END
      ORDER BY started_at DESC LIMIT 36)) activity ORDER BY position,started DESC`)
	if err == nil {
		seen := map[string]bool{}
		for rows.Next() {
			var raw, engine string
			var at time.Time
			if rows.Scan(&raw, &engine, &at) != nil {
				continue
			}
			u, e := url.Parse(raw)
			if e != nil || searchHosts[crawler.HostKey(u)] {
				continue
			}
			host := shortURL(raw)
			if seen[host] || host == "—" {
				continue
			}
			seen[host] = true
			label := "资源采集"
			if engine == "directory" {
				label = "网站发现"
			}
			a.Running = append(a.Running, ActivityItem{Kind: "site", Text: host, fmt: label, At: at, OK: true})
			if len(a.Running) >= 10 {
				break
			}
		}
		rows.Close()
	}
	rows, err = s.Pool.Query(ctx, `SELECT url, http_status, state, found_links, fetched_at FROM crawl_frontier
		WHERE fetched_at IS NOT NULL AND state NOT IN ('running','queued') ORDER BY fetched_at DESC LIMIT 14`)
	if err == nil {
		for rows.Next() {
			var u, state string
			var status, links int
			var at time.Time
			if rows.Scan(&u, &status, &state, &links, &at) == nil {
				if parsed, e := url.Parse(u); e == nil && searchHosts[crawler.HostKey(parsed)] {
					continue
				}
				it := ActivityItem{Kind: "fetch", Text: shortURL(u), At: at, OK: state == "done"}
				switch {
				case state == "done" && status == 304:
					it.fmt = "未变化"
				case state == "done" && links > 0:
					it.fmt, it.args = "发现资源链接 %d 条", []any{links}
				case state == "done":
					it.fmt, it.args = "HTTP %d · 未发现资源链接", []any{status}
				case state == "skipped":
					it.fmt = "已跳过"
				default:
					it.fmt = "失败，稍后重试"
				}
				a.Fetches = append(a.Fetches, it)
			}
		}
		rows.Close()
	}
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE fetched_at > now() - interval '1 minute'), count(*)
		FROM crawl_frontier WHERE fetched_at > now() - interval '5 minutes'`).Scan(&a.PagesMin, &a.Pages5Min)
	rows, err = s.Pool.Query(ctx, `SELECT j.kind, CASE WHEN src.kind IN ('search','netsearch','sitemap','rss','site') OR j.payload->>'source_id' LIKE 'search-%' THEN '' ELSE coalesce(src.kind,'') END, j.started_at
		FROM jobs j LEFT JOIN sources src ON src.id = j.payload->>'source_id'
		WHERE j.state='running' ORDER BY j.started_at DESC NULLS LAST LIMIT 8`)
	if err == nil {
		for rows.Next() {
			var kind, what string
			var at *time.Time
			if rows.Scan(&kind, &what, &at) == nil {
				it := ActivityItem{Kind: "job", Text: jobLabels[kind], Sub: what, OK: true, trText: true}
				if it.Text == "" {
					it.Text, it.trText = kind, false
				}
				if at != nil {
					it.At = *at
				}
				a.Running = append(a.Running, it)
			}
		}
		rows.Close()
	}
	rows, err = s.Pool.Query(ctx, `SELECT CASE WHEN src.kind IN ('search','netsearch','sitemap','rss','site') OR r.source_id LIKE 'search-%' THEN CASE WHEN src.kind IN ('sitemap','rss','site') THEN '站点采集' ELSE '联网搜索' END ELSE coalesce(src.kind,'站点采集') END, r.status, coalesce((r.stats->>'created')::int,0), coalesce((r.stats->>'new_links')::int,0), r.finished_at
		FROM crawl_runs r LEFT JOIN sources src ON src.id = r.source_id
		WHERE r.finished_at IS NOT NULL ORDER BY r.finished_at DESC LIMIT 8`)
	if err == nil {
		for rows.Next() {
			var name, status string
			var created, links int
			var at time.Time
			if rows.Scan(&name, &status, &created, &links, &at) == nil {
				a.Runs = append(a.Runs, ActivityItem{Kind: "run", Text: name, fmt: "新增 %d · 新链接 %d · %s", args: []any{created, links, runLabel(status)},
					OK: status == "completed" || status == "no_updates" || status == "partial", At: at, trText: true})
			}
		}
		rows.Close()
	}
	rows, err = s.Pool.Query(ctx, `SELECT r.id, r.title, c.name, r.created_at FROM resources r JOIN categories c ON c.slug=r.category
		WHERE r.status='published' AND NOT ($1 AND r.category='adult') ORDER BY r.created_at DESC LIMIT 8`, s.st(ctx).HideAdult)
	if err == nil {
		for rows.Next() {
			var id int64
			var title, cat string
			var at time.Time
			if rows.Scan(&id, &title, &cat, &at) == nil {
				a.NewItems = append(a.NewItems, ActivityItem{Kind: "new", Text: title, fmt: cat, Link: fmt.Sprintf("/r/%d", id), OK: true, At: at})
			}
		}
		rows.Close()
	}
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM resources WHERE status='published' AND created_at > now() - interval '1 hour'`).Scan(&a.NewHour)
	a.Sys = s.sysSummary(ctx)
	return a, nil
}

func (s *Server) sysSummary(ctx context.Context) SysSummary {
	var st sysstat.Stats
	var raw []byte
	sum := SysSummary{}
	if s.Pool.QueryRow(ctx, `SELECT info->'sys',coalesce(info->>'disk_paused','false')='true' FROM worker_heartbeats WHERE seen_at > now() - interval '2 minutes' AND info ? 'sys'
		ORDER BY seen_at DESC LIMIT 1`).Scan(&raw, &sum.StoragePaused) == nil && json.Unmarshal(raw, &st) == nil {
		sum.WorkerSeen = true
	} else {
		st = sysstat.Read()
	}
	sum.Known = st.MemTotal > 0
	sum.CPUPct, sum.MemPct, sum.DiskPct = st.CPUPct, st.MemUsedPct(), st.DiskUsedPct()
	sum.MemUsed, sum.MemTotal, sum.DiskFree, sum.DiskTotal = st.MemUsed(), st.MemTotal, st.DiskFree, st.DiskTotal
	sum.NetRx, sum.NetTx, sum.Uptime, sum.Load1, sum.CPUs = st.NetRxRate, st.NetTxRate, st.Uptime, st.Load[0], st.CPUs
	_ = s.Pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&sum.DBSize)
	sum.DiskLevel = "good"
	switch {
	case sum.DiskPct >= 92 || (sum.DiskTotal > 0 && sum.DiskFree < 2<<30):
		sum.DiskLevel = "critical"
	case sum.DiskPct >= 80 || (sum.DiskTotal > 0 && sum.DiskFree < 10<<30):
		sum.DiskLevel = "warning"
	}
	return sum
}

// Localized returns a copy with messages in lang.
func (a Activity) Localized(lang string) Activity {
	loc := func(in []ActivityItem) []ActivityItem {
		out := make([]ActivityItem, len(in))
		for i, it := range in {
			if it.fmt != "" {
				args := make([]any, len(it.args))
				for j, v := range it.args {
					if sv, ok := v.(string); ok {
						v = i18n.T(lang, sv)
					}
					args[j] = v
				}
				it.Sub = i18n.Tf(lang, it.fmt, args...)
			}
			if it.trText {
				it.Text = i18n.T(lang, it.Text)
			}
			out[i] = it
		}
		return out
	}
	a.Fetches, a.Running, a.Runs, a.NewItems = loc(a.Fetches), loc(a.Running), loc(a.Runs), loc(a.NewItems)
	return a
}

func (s *Server) handleActivityAPI(w http.ResponseWriter, r *http.Request) {
	if a := s.currentAdmin(r); !s.st(r.Context()).PublicStatus && (a == nil || a.MustChange) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "status page disabled"})
		return
	}
	lang, _ := s.uiLanguage(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.activity(r.Context()).Localized(lang))
}
