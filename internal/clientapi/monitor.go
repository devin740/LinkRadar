package clientapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/metrics"
)

// Status shares the web collector and its per-instance cache. Large scans
// belong to this on-demand report, never to the live queue polling path.
func (a *API) monitor(ctx context.Context, hide bool) (out wire.Page, err error) {
	a.statsOnce.Do(func() { a.stats = metrics.New(a.Pool) })
	o, e := a.stats.Overview(ctx, a.Settings.Get(ctx).CollectionPaused)
	if e != nil {
		return out, e
	}
	d := a.stats.Detail(ctx)
	out.Status = o.Level
	out.Generated = o.GeneratedAt.UTC().Format(time.RFC3339)
	for _, h := range o.Hourly {
		out.Hourly = append(out.Hourly, wire.Hour{Start: h.Start.UTC().Format(time.RFC3339), Created: h.Created, Updated: h.Updated})
	}
	add := func(group, key, label string, value int) {
		out.Options = append(out.Options, wire.Facet{Kind: group, Value: key, Label: label, Count: value})
	}
	for _, g := range []struct {
		kind string
		data []metrics.NamedCount
	}{
		{"category", o.Categories}, {"provider", o.Providers}, {"links", o.CheckStates}, {"tables", d.Tables}, {"checks", d.Checks7d}, {"failures", d.Failures}, {"sites", o.SiteSources},
	} {
		for _, x := range g.data {
			if hide && x.Key == "adult" {
				continue
			}
			if x.Count > 0 {
				add(g.kind, x.Key, x.Name, x.Count)
			}
		}
	}
	for _, k := range []struct {
		label string
		n     int
	}{
		{"已收录资源", o.Resources}, {"24 小时新增", o.New24h}, {"24 小时更新", o.Updated24h}, {"采集运行", o.Runs24h}, {"失败运行", o.RunsFailed24h},
		{"链接", o.Links}, {"未分类", o.Uncategorized}, {"来源正常", o.SourcesOK}, {"已启用", o.SourcesTotal}, {"在线工作进程", o.WorkersAlive},
		{"近一小时抓取", d.Pages1h}, {"24 小时抓取", d.Pages24h}, {"新增网站", d.NewSites24h}, {"资源页", d.ResourcePages24h}, {"待抓取", d.CrawlQueue}, {"已抓取", d.CrawlDone},
		{"7 天链接检查", o.Checks7d}, {"7 天有效链接", o.ChecksValid7d}, {"搜索提交", d.Searches24h}, {"联网搜索", d.SearchTasks24h},
	} {
		add("summary", k.label, k.label, k.n)
	}
	for _, x := range d.Origins {
		day := x.Day.Format("2006-01-02")
		add("origins", day, "网站", x.Site)
		add("origins", day, "全网爬虫", x.Web)
		add("origins", day, "联网搜索", x.Search)
		add("origins", day, "其他", x.Other)
	}
	st := d.Web
	if d.Worker != nil {
		st = *d.Worker
	}
	add("system", "connections", "数据库连接", d.DBConns)
	add("bytes", "database", "数据库大小", d.DBSize)
	if st.DiskTotal > 0 {
		add("bytes", "free", "磁盘可用", int(st.DiskFree))
		add("percent", "disk", "磁盘占用", st.DiskUsedPct())
	}
	if st.MemTotal > 0 {
		add("bytes", "mem", "已用内存", int(st.MemUsed()))
		add("percent", "memory", "内存占用", st.MemUsedPct())
	}
	if st.CPUPct >= 0 {
		add("percent", "cpu", "CPU", st.CPUPct)
	}
	if st.NetRxRate > 0 || st.NetTxRate > 0 {
		add("speed", "rx", "接收", int(st.NetRxRate))
		add("speed", "tx", "发送", int(st.NetTxRate))
	}
	if st.Uptime > 0 {
		add("system", "uptime", "运行小时", int(st.Uptime/3600))
	}
	// Attribute only numeric diagnostics. Never expose search terms, raw
	// records, or the diagnostic blob from a different server version.
	// Collection includes timestamps in addition to numeric values.
	var raw struct {
		Windows map[string]map[string]json.RawMessage `json:"collection"`
		Search  map[string]int                        `json:"search_1440_minutes"`
		Class   json.RawMessage                       `json:"reclassification"`
		Due     int                                   `json:"due_unchecked"`
		Oldest  float64                               `json:"oldest_pending_seconds"`
	}
	if err = a.Pool.QueryRow(ctx, "SELECT payload FROM core_diagnostics").Scan(&raw); err != nil {
		return
	}
	add("system", "checks", "待检查链接", raw.Due)
	add("system", "oldest", "最久待入库（秒）", int(raw.Oldest))
	for _, h := range []string{"24", "168"} {
		for _, k := range []string{"candidates", "created", "duplicates", "rejected", "failed_runs"} {
			var n int
			if json.Unmarshal(raw.Windows[h][k], &n) == nil {
				add("window"+h, k, k, n)
			}
		}
	}
	for _, k := range []string{"submissions", "terms", "requests", "started", "offline", "replays"} {
		add("search", k, k, raw.Search[k])
	}
	var progress map[string]json.RawMessage
	if json.Unmarshal(raw.Class, &progress) == nil {
		for _, k := range []string{"processed", "changed", "failures", "locked"} {
			var n int
			if json.Unmarshal(progress[k], &n) == nil {
				add("classifier", k, k, n)
			}
		}
	}
	for _, w := range o.Workers {
		if w.Alive {
			out.Items = append(out.Items, wire.Item{ID: fmt.Sprint(len(out.Items) + 1), Date: w.Started.UTC().Format(time.RFC3339), Updated: w.Seen.UTC().Format(time.RFC3339)})
		}
	}
	return
}
