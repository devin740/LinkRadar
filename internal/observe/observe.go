// Package observe provides the long-running observation report and the explicit demo loader.
package observe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
)

type SourceLine struct {
	Source     string `json:"source"`
	Runs       int    `json:"runs"`
	Completed  int    `json:"completed"`
	Partial    int    `json:"partial"`
	NoUpdates  int    `json:"no_updates"`
	Failed     int    `json:"failed"`
	Candidates int    `json:"candidates"`
	Created    int    `json:"created"`
	Updated    int    `json:"updated"`
	LastError  string `json:"last_error,omitempty"`
}

type ReportData struct {
	Diagnostics      json.RawMessage  `json:"diagnostics"`
	GeneratedAt      time.Time        `json:"generated_at"`
	WindowHours      float64          `json:"window_hours"`
	FirstRunAt       *time.Time       `json:"first_run_at"`
	ObservedHours    float64          `json:"observed_hours"`
	Workers          []map[string]any `json:"workers"`
	Sources          []SourceLine     `json:"sources"`
	Resources        int              `json:"resources_published"`
	ResourcesNew     int              `json:"resources_new_in_window"`
	Links            int              `json:"links_total"`
	LinksByProvider  map[string]int   `json:"links_by_provider"`
	Jobs             map[string]int   `json:"jobs_by_state"`
	LeaseRecoveries  int              `json:"lease_recoveries"`
	WorkerStarts     int              `json:"worker_starts"`
	Cooldowns        int              `json:"source_cooldowns"`
	CheckerAnomalies int              `json:"checker_anomalies"`
	StagedPending    int              `json:"staged_pending"`
	StagedFailed     int              `json:"staged_failed"`
	HourlyCreated    []int            `json:"hourly_created"`
}

// Report prints real measurements from the database: how long collection has actually been
// running, what it produced, errors and recovery events. It makes no stability claims.
func Report(ctx context.Context, pool *pgxpool.Pool, window time.Duration, asJSON bool, w io.Writer) error {
	r := ReportData{GeneratedAt: time.Now().UTC(), WindowHours: window.Hours(), LinksByProvider: map[string]int{}, Jobs: map[string]int{}}
	if err := pool.QueryRow(ctx, "SELECT payload FROM core_diagnostics").Scan(&r.Diagnostics); err != nil {
		return err
	}
	secs := int(window.Seconds())
	_ = pool.QueryRow(ctx, `SELECT min(started_at) FROM crawl_runs`).Scan(&r.FirstRunAt)
	if r.FirstRunAt != nil {
		r.ObservedHours = time.Since(*r.FirstRunAt).Hours()
	}
	rows, err := pool.Query(ctx, `SELECT worker_id, started_at, seen_at, seen_at > now() - interval '1 minute' AND NOT info @> '{"stopped":true}' FROM worker_heartbeats ORDER BY seen_at DESC`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var st, seen time.Time
		var alive bool
		_ = rows.Scan(&id, &st, &seen, &alive)
		r.Workers = append(r.Workers, map[string]any{"id": id, "started_at": st, "last_seen": seen, "alive": alive, "uptime_hours": seen.Sub(st).Hours()})
	}
	rows.Close()
	rows, err = pool.Query(ctx, `SELECT source_id, count(*), count(*) FILTER (WHERE status='completed'), count(*) FILTER (WHERE status='partial'),
		count(*) FILTER (WHERE status='no_updates'), count(*) FILTER (WHERE status IN ('failed','timeout')),
		coalesce(sum((stats->>'candidates')::int),0), coalesce(sum((stats->>'created')::int),0), coalesce(sum((stats->>'updated')::int),0),
		coalesce((array_agg(error ORDER BY id DESC) FILTER (WHERE error <> ''))[1], '')
		FROM crawl_runs WHERE started_at > now() - $1 * interval '1 second' GROUP BY source_id ORDER BY source_id`, secs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var l SourceLine
		_ = rows.Scan(&l.Source, &l.Runs, &l.Completed, &l.Partial, &l.NoUpdates, &l.Failed, &l.Candidates, &l.Created, &l.Updated, &l.LastError)
		if l.LastError != "" {
			l.LastError = "see private source log"
		}
		if len(l.LastError) > 160 {
			l.LastError = l.LastError[:160]
		}
		r.Sources = append(r.Sources, l)
	}
	rows.Close()
	_ = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE created_at > now() - $1 * interval '1 second') FROM resources WHERE status='published'`, secs).Scan(&r.Resources, &r.ResourcesNew)
	rows, _ = pool.Query(ctx, `SELECT provider, count(*) FROM resource_links GROUP BY provider`)
	for rows.Next() {
		var p string
		var n int
		_ = rows.Scan(&p, &n)
		r.LinksByProvider[p] = n
		r.Links += n
	}
	rows.Close()
	rows, _ = pool.Query(ctx, `SELECT state, count(*) FROM jobs GROUP BY state`)
	for rows.Next() {
		var s string
		var n int
		_ = rows.Scan(&s, &n)
		r.Jobs[s] = n
	}
	rows.Close()
	_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='lease_reaped'), count(*) FILTER (WHERE kind='worker_start'),
		count(*) FILTER (WHERE kind='source_cooldown'), count(*) FILTER (WHERE kind='checker_anomaly')
		FROM events WHERE created_at > now() - $1 * interval '1 second'`, secs).Scan(&r.LeaseRecoveries, &r.WorkerStarts, &r.Cooldowns, &r.CheckerAnomalies)
	_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='pending'), count(*) FILTER (WHERE state='failed') FROM staged_items`).Scan(&r.StagedPending, &r.StagedFailed)
	hours := int(window.Hours())
	if hours > 168 {
		hours = 168
	}
	r.HourlyCreated = make([]int, hours)
	rows, _ = pool.Query(ctx, `SELECT floor(extract(epoch FROM now() - created_at)/3600)::int, count(*) FROM resources WHERE created_at > now() - $1 * interval '1 hour' GROUP BY 1`, hours)
	for rows.Next() {
		var h, n int
		_ = rows.Scan(&h, &n)
		if h >= 0 && h < hours {
			r.HourlyCreated[hours-1-h] = n
		}
	}
	rows.Close()
	if !asJSON {
		fmt.Fprintf(w, "Local diagnostics %s\n", r.Diagnostics)
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	fmt.Fprintf(w, "LinkRadar 运行观察报告  生成于 %s（UTC）\n", r.GeneratedAt.Format(time.RFC3339))
	if r.FirstRunAt != nil {
		fmt.Fprintf(w, "首次采集运行：%s；至今实际观察 %.1f 小时（仅陈述事实，不代表稳定性结论）\n", r.FirstRunAt.Format(time.RFC3339), r.ObservedHours)
	} else {
		fmt.Fprintln(w, "尚无采集运行记录")
	}
	fmt.Fprintf(w, "\nWorker：\n")
	for _, wk := range r.Workers {
		fmt.Fprintf(w, "  %-36v 存活=%v 已运行 %.1f 小时，最近心跳 %v\n", wk["id"], wk["alive"], wk["uptime_hours"], wk["last_seen"].(time.Time).Format(time.RFC3339))
	}
	fmt.Fprintf(w, "\n最近 %.0f 小时各来源（运行/完成/部分/无更新/失败；候选/新增/更新）：\n", r.WindowHours)
	for _, l := range r.Sources {
		fmt.Fprintf(w, "  %-22s %3d/%3d/%3d/%3d/%3d  %6d/%6d/%6d  %s\n", l.Source, l.Runs, l.Completed, l.Partial, l.NoUpdates, l.Failed, l.Candidates, l.Created, l.Updated, l.LastError)
	}
	fmt.Fprintf(w, "\n资源库：已发布 %d（窗口内新增 %d），链接 %d %v\n", r.Resources, r.ResourcesNew, r.Links, r.LinksByProvider)
	fmt.Fprintf(w, "任务：%v；暂存待入库 %d，入库失败 %d\n", r.Jobs, r.StagedPending, r.StagedFailed)
	fmt.Fprintf(w, "恢复/异常事件：租约回收 %d，worker 启动 %d，来源冷却 %d，检查器异常 %d\n", r.LeaseRecoveries, r.WorkerStarts, r.Cooldowns, r.CheckerAnomalies)
	fmt.Fprintf(w, "逐小时新增（旧→新）：%v\n", r.HourlyCreated)
	return nil
}

// LoadDemo parses the bundled fixtures with the real adapters and ingests them as test data.
func LoadDemo(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, dir string) (int, error) {
	p := ingest.New(pool, ingest.Options{AutoPublish: true, HideAdult: cfg.HideAdult})
	if err := p.ReloadRules(ctx); err != nil {
		return 0, err
	}
	var cands []ingest.Candidate
	read := func(name string, gb bool) (*goquery.Document, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if gb {
			if b, err = simplifiedchinese.GB18030.NewDecoder().Bytes(b); err != nil {
				return nil, err
			}
		}
		return goquery.NewDocumentFromReader(bytes.NewReader(b))
	}
	add := func(src, key, page string, d sources.Detail) {
		c := ingest.Candidate{SourceID: "demo:" + src, ItemKey: key, PageURL: page, Title: d.Title, Description: d.Description, SourceCategory: d.Category, IsTest: true}
		for _, f := range d.Links {
			c.Links = append(c.Links, ingest.CandidateLink{URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: f.Evidence})
		}
		cands = append(cands, c)
	}
	if prof, ok := sources.Profile("datedlist"); ok {
		if doc, err := read("datedlist_detail.html", true); err == nil {
			add("datedlist", "60931", "https://www.datedlist.example/bd/20261111/60931.htm", prof.ParseDetail(doc, "https://www.datedlist.example/bd/20261111/60931.htm"))
		}
	}
	if prof, ok := sources.Profile("categorylist"); ok {
		if doc, err := read("categorylist_detail.html", false); err == nil {
			add("categorylist", "30166", "https://www.categorylist.example/dianshiju/guoju/30166.html", prof.ParseDetail(doc, "https://www.categorylist.example/dianshiju/guoju/30166.html"))
		}
	}
	if prof, ok := sources.Profile("inlineepisodes"); ok {
		if doc, err := read("inlineepisodes_new.html", false); err == nil {
			for i, it := range prof.ParseList(doc, "https://inlineepisodes.example/new/") {
				if i >= 30 {
					break
				}
				add("inlineepisodes", it.Key, it.URL, sources.Detail{Title: it.Title, Links: it.InlineLinks, Category: "短剧"})
			}
		}
	}
	if doc, err := read("article_page.html", false); err == nil {
		d := sources.ParseGenericDetail(doc, "h1.tit", "#article-body, #article-down", []string{" - 文章目录"})
		d.Category = "软件"
		add("articlesitemap", "f79edce32586e6fac2242c09", "https://articles.example/safe/f79edce32586e6fac2242c09.html", d)
	}
	n := 0
	for _, r := range p.IngestBatch(ctx, cands) {
		if r.Status != "failed" && r.Status != "rejected" {
			n++
		}
	}
	return n, nil
}
