package metrics

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/sysstat"
)

// Detail is the extended status: system resources, storage and collection statistics.
type Detail struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Worker      *sysstat.Stats `json:"worker,omitempty"` // newest live worker
	Web         sysstat.Stats  `json:"web"`
	DBSize      int            `json:"db_size"`
	DBConns     int            `json:"db_conns"`
	Tables      []NamedCount   `json:"tables"` // Count = bytes

	Pages1h, Pages24h, NewSites24h, ResourcePages24h, CrawlQueue, CrawlDone int
	Failures                                                                []NamedCount
	Engines                                                                 []EngineStat
	Origins                                                                 []OriginDay
	Checks7d                                                                []NamedCount
	Searches24h, SearchTasks24h                                             int
}

type EngineStat struct {
	ID, Name, Status           string
	Enabled                    bool
	Calls, OK, Failed, Results int
	AvgMS                      int
	LastError                  string
}

type OriginDay struct {
	Day                      time.Time
	Site, Web, Search, Other int
}

func (o OriginDay) Total() int { return o.Site + o.Web + o.Search + o.Other }

var failNames = map[string]string{"network_error": "网络错误", "timeout": "超时", "not_found": "页面不存在", "access_restricted": "访问受限",
	"login_required": "需要登录", "server_error": "服务器错误", "robots.txt": "robots.txt 禁止", "robots.txt:": "robots.txt 读取失败", "excluded": "已排除", "blocked": "被拦截",
	"too_large": "页面过大", "rate_limited": "限流", "not": "非网页", "parse:": "解析失败"}

type detailCache struct {
	mu sync.Mutex
	d  *Detail
	at time.Time
}

var dcache detailCache

// Detail computes (cached for 30 s) the extended status.
func (c *Collector) Detail(ctx context.Context) *Detail {
	dcache.mu.Lock()
	defer dcache.mu.Unlock()
	if dcache.d != nil && time.Since(dcache.at) < 30*time.Second {
		d := *dcache.d
		d.Web = sysstat.Read()
		return &d
	}
	p := c.pool
	d := &Detail{GeneratedAt: time.Now().UTC(), Web: sysstat.Read()}
	var raw []byte
	if p.QueryRow(ctx, `SELECT info->'sys' FROM worker_heartbeats WHERE seen_at > now() - interval '2 minutes' AND info ? 'sys' ORDER BY seen_at DESC LIMIT 1`).Scan(&raw) == nil {
		var s sysstat.Stats
		if json.Unmarshal(raw, &s) == nil {
			d.Worker = &s
		}
	}
	_ = p.QueryRow(ctx, `SELECT pg_database_size(current_database()), (SELECT count(*) FROM pg_stat_activity WHERE datname=current_database())`).Scan(&d.DBSize, &d.DBConns)
	if rows, err := p.Query(ctx, `SELECT c.relname, pg_total_relation_size(c.oid) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname='public' AND c.relkind='r' ORDER BY 2 DESC LIMIT 8`); err == nil {
		for rows.Next() {
			var n NamedCount
			var size int64
			if rows.Scan(&n.Key, &size) == nil {
				n.Name, n.Count = tableNames[n.Key], int(size)
				if n.Name == "" {
					n.Name = n.Key
				}
				d.Tables = append(d.Tables, n)
			}
		}
		rows.Close()
	}
	_ = p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE fetched_at > now() - interval '1 hour'), count(*) FILTER (WHERE fetched_at > now() - interval '24 hours'),
		count(*) FILTER (WHERE fetched_at > now() - interval '24 hours' AND found_links > 0), count(*) FILTER (WHERE state='queued'), count(*) FILTER (WHERE state='done')
		FROM crawl_frontier`).Scan(&d.Pages1h, &d.Pages24h, &d.ResourcePages24h, &d.CrawlQueue, &d.CrawlDone)
	_ = p.QueryRow(ctx, `SELECT count(*) FROM sites WHERE first_seen_at > now() - interval '24 hours'`).Scan(&d.NewSites24h)
	if rows, err := p.Query(ctx, `SELECT split_part(error, ' ', 1), count(*) FROM crawl_frontier
		WHERE state IN ('failed','skipped') AND fetched_at > now() - interval '24 hours' GROUP BY 1 ORDER BY 2 DESC LIMIT 8`); err == nil {
		for rows.Next() {
			var n NamedCount
			if rows.Scan(&n.Key, &n.Count) == nil {
				n.Name = failNames[n.Key]
				if n.Name == "" {
					n.Name = strings.TrimSuffix(n.Key, ":")
				}
				d.Failures = append(d.Failures, n)
			}
		}
		rows.Close()
	}
	if rows, err := p.Query(ctx, `SELECT s.id, s.name, s.status, s.enabled, s.last_error,
		count(r.id), count(r.id) FILTER (WHERE r.status IN ('completed','no_updates')), count(r.id) FILTER (WHERE r.status='failed'),
		coalesce(sum((r.stats->>'candidates')::int), 0), coalesce(avg((r.stats->>'took_ms')::int), 0)::int
		FROM sources s LEFT JOIN crawl_runs r ON r.source_id=s.id AND r.started_at > now() - interval '24 hours'
		WHERE s.kind='search' GROUP BY s.id ORDER BY 7 DESC, s.id`); err == nil {
		for rows.Next() {
			var e EngineStat
			if rows.Scan(&e.ID, &e.Name, &e.Status, &e.Enabled, &e.LastError, &e.Calls, &e.OK, &e.Failed, &e.Results, &e.AvgMS) == nil {
				e.Name = strings.TrimPrefix(e.Name, "网盘搜索 · ")
				d.Engines = append(d.Engines, e)
			}
		}
		rows.Close()
	}
	if rows, err := p.Query(ctx, `SELECT date_trunc('day', created_at),
		count(*) FILTER (WHERE origin_source NOT LIKE 'web:%' AND origin_source NOT LIKE 'search-%' AND origin_source NOT IN ('import','dht','native-dht')),
		count(*) FILTER (WHERE origin_source LIKE 'web:%'), count(*) FILTER (WHERE origin_source LIKE 'search-%'),
		count(*) FILTER (WHERE origin_source IN ('import','dht','native-dht'))
		FROM resources WHERE created_at > now() - interval '14 days' GROUP BY 1 ORDER BY 1 DESC`); err == nil {
		for rows.Next() {
			var o OriginDay
			if rows.Scan(&o.Day, &o.Site, &o.Web, &o.Search, &o.Other) == nil {
				d.Origins = append(d.Origins, o)
			}
		}
		rows.Close()
	}
	if rows, err := p.Query(ctx, `SELECT state, count(*) FROM check_records WHERE checked_at > now() - interval '7 days' AND applied GROUP BY 1 ORDER BY 2 DESC`); err == nil {
		for rows.Next() {
			var n NamedCount
			if rows.Scan(&n.Key, &n.Count) == nil {
				n.Name = checkNames[n.Key]
				d.Checks7d = append(d.Checks7d, n)
			}
		}
		rows.Close()
	}
	_ = p.QueryRow(ctx, `SELECT coalesce(sum(count),0) FROM search_queries WHERE last_at > now() - interval '24 hours'`).Scan(&d.Searches24h)
	_ = p.QueryRow(ctx, `SELECT count(*) FROM search_tasks WHERE created_at > now() - interval '24 hours'`).Scan(&d.SearchTasks24h)
	dcache.d, dcache.at = d, time.Now()
	return d
}

var tableNames = map[string]string{"resources": "资源", "resource_links": "链接", "link_occurrences": "出现记录", "crawl_frontier": "爬取队列",
	"sites": "网站", "site_links": "网站关系", "classifications": "分类记录", "check_records": "检查记录", "jobs": "任务", "crawl_runs": "运行记录",
	"events": "事件", "raw_samples": "原始样本", "source_items": "来源条目", "staged_items": "暂存区", "search_tasks": "搜索任务", "robots_cache": "robots 缓存"}
