package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/jackc/pgx/v5"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// EnabledEngines returns the search engines whose sources are enabled and not cooling down.
func (rt *Runtime) EnabledEngines(ctx context.Context) []netsearch.Engine {
	if rt.Settings != nil && !rt.Settings.Get(ctx).OnlineSearchEnabled {
		return nil
	}
	rows, err := rt.Pool.Query(ctx, `SELECT s.id, src.config,
 coalesce((SELECT CASE WHEN count(*)>=3 THEN
   (1.0+sum(least(12,coalesce((r.stats->>'created')::int,0)))) /
   (4.0+sum(greatest(1,coalesce((r.stats->>'requests')::int,0))) +
         sum(least(18000,greatest(0,(r.stats->>'took_ms')::int)))/3000.0)
 END FROM (SELECT stats FROM crawl_runs
    WHERE source_id=s.id AND started_at>now()-interval '24 hours' AND finished_at IS NOT NULL
    ORDER BY started_at DESC LIMIT 20) r),0.25)::float8
 FROM enabled_search_sources s JOIN sources src ON src.id=s.id WHERE coalesce(s.cooldown_until <= now(), true)`)
	if err != nil {
		return nil
	}
	on := map[string]float64{}
	var configured []netsearch.Engine
	for rows.Next() {
		var id string
		var score float64
		var cfg netsearch.UserSource
		if rows.Scan(&id, &cfg, &score) == nil {
			if e := cfg.Engine(); e != nil && netsearch.SourceID(e.ID()) == id {
				configured = append(configured, e)
			}
			on[id] = score
		}
	}
	rows.Close()
	all := rt.Engines
	if all == nil {
		all = configured
	}
	var out []netsearch.Engine
	for _, e := range all {
		if _, ok := on[netsearch.SourceID(e.ID())]; ok && (e.ID() != "searxng" || netsearch.SearxReady()) && (e.ID() != "torznab" || netsearch.TorznabURL() != "") {
			out = append(out, e)
		}
	}
	// Keep first-party checks and query-specific routes ahead of the
	// external pool. Without observations the static order is retained.
	score := func(e netsearch.Engine) float64 {
		switch e.ID() {
		case "origin", "swarm", "publishers":
			return 100
		case "ubuntu", "webtorrent", "japan":
			return 50
		}
		return on[netsearch.SourceID(e.ID())]
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	return out
}

type engineOutcome struct {
	Engine  string
	Found   int // resources created or matched
	New     int // new links
	Report  netsearch.EngineReport
	Results []int64
}

// netsearchIngest searches kw on the engines and files every engine's results through the
// ingest pipeline as soon as that engine answers. Each engine records a run of its own
// source (status, yield, failures and cooldown work as for any other source).
func (rt *Runtime) netsearchIngest(ctx context.Context, kw string, engines []netsearch.Engine, perEngine time.Duration,
	onEngine func(o engineOutcome)) []engineOutcome {
	var mu sync.Mutex
	var outs []engineOutcome
	started := time.Now()
	client := *rt.Search
	t := topics[kw]
	lang, cat := t.language, t.category
	if lang == "global" {
		lang = "en"
	}
	if cat == "all" {
		cat = ""
	}
	if lang == "" {
		// Title-derived topics carry the language observed at ingestion.
		_ = rt.Pool.QueryRow(ctx, `SELECT lang FROM harvest_topics WHERE query_key=$1 AND lang NOT IN ('und','global')`, topicKey(kw)).Scan(&lang)
	}
	ui := rt.Settings.Get(ctx).CollectionLanguage
	if ui == "" {
		ui = "en"
	}
	plan := netsearch.NewPlan(kw, ui, lang, cat, "")
	client.Language, client.Background, client.Plan, client.Total = plan.Language, true, &plan, netsearch.Budget(24)
	engines = rt.backgroundEngines(ctx, plan.BackgroundPool(engines), plan.Language)

	netsearch.Run(ctx, &client, engines, kw, perEngine, func(e netsearch.Engine, hits []netsearch.Hit, rep netsearch.EngineReport) {
		o := engineOutcome{Engine: e.ID(), Report: rep}
		cands := netsearch.Candidates(e.ID(), hits)
		agg := map[string]int{}
		links := 0
		for i, c := range cands {
			cands[i].HarvestEngine, cands[i].HarvestLanguage = e.ID(), plan.Language
			links += len(c.Links)
		}
		if len(cands) > 0 {
			for _, r := range rt.Pipeline.IngestBatch(ctx, cands) {
				agg[r.Status]++
				if r.ResourceID > 0 {
					o.Found++
					o.New += r.NewLinks
					o.Results = append(o.Results, r.ResourceID)
				}
			}
		}
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		if err := pgx.BeginFunc(bg, rt.Pool, func(tx pgx.Tx) error {
			rep.Candidates = len(cands)
			rep.New = o.New
			if err := daily(bg, tx, "collect", e.ID(), rep.Language, rep.Category, false, rep, 0); err != nil {
				return err
			}
			return recordEngineRun(bg, tx, started, rep, len(cands), links, agg, o.New)
		}); err != nil {
			o.Report.Error = "storage"
		}
		mu.Lock()
		outs = append(outs, o)
		mu.Unlock()
		if onEngine != nil {
			onEngine(o)
		}
	})
	return outs
}

func recordEngineRun(bg context.Context, db jobs.Querier, started time.Time, rep netsearch.EngineReport, cands, links int, agg map[string]int, newLinks int) error {
	src := netsearch.SourceID(rep.Engine)
	status, zero := "completed", ""
	if rep.Error != "" {
		status, zero = "failed", sources.ZeroNetwork
		if strings.Contains(rep.Error, "rate_limited") {
			zero = sources.ZeroRateLimited
		} else if strings.Contains(rep.Error, "access_restricted") {
			zero = sources.ZeroRestricted
		} else if strings.Contains(rep.Error, sources.ZeroStructureChanged) {
			zero = sources.ZeroStructureChanged
		} else if strings.Contains(rep.Error, sources.ZeroNoLinks) {
			zero = sources.ZeroNoLinks
		}
	} else if cands == 0 {
		status, zero = "no_updates", sources.ZeroNoUpdates
	}
	stats, _ := json.Marshal(map[string]any{"requests": rep.Requests, "raw_hits": rep.Raw, "candidates": cands, "links": links, "created": agg["created"], "updated": agg["updated"],
		"rejected": agg["rejected"], "unchanged": agg["unchanged"], "new_links": newLinks, "took_ms": int64(rep.Took), "notes": []string{fmt.Sprintf("%d 条，%d ms", rep.Hits, int64(rep.Took))}})
	_, err := db.Exec(bg, `INSERT INTO crawl_runs (source_id, mode, status, zero_reason, stats, error, started_at, finished_at)
		VALUES ($1,'search',$2,$3,$4,$5,$6,now())`, src, status, zero, stats, rep.Error, started)
	if err != nil {
		return err
	}
	if status == "failed" {
		// One origin cannot put all other publishers into cooldown. The
		// fetcher applies the normal shared per-host throttle and Retry-After.
		if rep.Engine == "origin" || rep.Engine == "publishers" {
			_, err = db.Exec(bg, `UPDATE sources SET last_run_at=now(), last_error=$2, last_error_kind=$3, status='degraded', updated_at=now() WHERE id=$1`, src, rep.Error, zero)
			return err
		}
		// Restrictions rest immediately. Other failures rest after three attempts: the engine rests (doubling, up to a day) like any source
		_, err = db.Exec(bg, `UPDATE sources SET consecutive_failures=consecutive_failures+1, last_error=$2, last_error_kind=$3, last_run_at=now(),
			status = CASE WHEN $4 OR consecutive_failures+1 >= 3 THEN 'cooldown' ELSE 'degraded' END,
			cooldown_until = CASE WHEN $4 OR consecutive_failures+1 >= 3 THEN now() + least(cooldown_seconds * power(2, greatest(0,least(consecutive_failures-2, 6))), 86400) * interval '1 second' ELSE cooldown_until END,
			updated_at=now() WHERE id=$1`, src, rep.Error, zero, zero == sources.ZeroRestricted || zero == sources.ZeroRateLimited)
		return err
	}
	_, err = db.Exec(bg, `UPDATE sources SET status='ok', consecutive_failures=0, last_error='', last_error_kind='', last_run_at=now(), last_success_at=now(),
		cooldown_until=NULL, updated_at=now() WHERE id=$1`, src)
	return err
}

// ---------------- keyword harvesting through the aggregate search ----------------

// harvestAdapter is the "netsearch" source: every run searches a few due keywords (hot
// searches, names of newly collected works, built-in topics) on all enabled engines.
type harvestAdapter struct {
	rt     *Runtime
	manual []string
	perRun int
}

type harvestConfig struct {
	Topics       []string `json:"topics"`
	TopicsPerRun int      `json:"topics_per_run"`
}

func (a *harvestAdapter) Capabilities() []string {
	return []string{sources.CapSearch, sources.CapDetail}
}

func (a *harvestAdapter) Discover(ctx context.Context, env *sources.Env, mode string, raw json.RawMessage) (*sources.Result, error) {
	res := &sources.Result{Cursor: raw}
	if mode == "backfill" {
		res.Done, res.ZeroReason = true, sources.ZeroNoUpdates
		return res, nil
	}
	if err := a.rt.importBookCatalogs(ctx); err != nil {
		res.Notes = append(res.Notes, "本机书目导入失败，请检查 CSV 格式")
	}
	n := a.perRun
	if n <= 0 {
		n = 6
	}
	topics, err := a.rt.pickHarvestTopics(ctx, n, a.manual)
	if err != nil {
		return res, err
	}
	engines := a.rt.EnabledEngines(ctx)
	if len(topics) == 0 || len(engines) == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
		res.Notes = append(res.Notes, "暂无到期的关键词或没有启用的搜索引擎")
		return res, nil
	}
	for _, kw := range topics {
		engines = a.rt.EnabledEngines(ctx)
		if len(engines) == 0 {
			break
		}
		if ctx.Err() != nil {
			break
		}
		outs := a.rt.netsearchIngest(ctx, kw, engines, 40*time.Second, nil)
		found, newLinks, failed := 0, 0, 0
		for _, o := range outs {
			found += o.Found
			newLinks += o.New
			if o.Report.Error != "" {
				failed++
			}
		}
		a.rt.harvestDone(ctx, kw, found)
		for _, o := range outs {
			res.Stats.Requests += o.Report.Requests
		}
		if failed == len(outs) && failed > 0 {
			res.Partial = true
			res.ZeroReason = sources.ZeroNetwork
		}
		res.Stats.Candidates += found
		res.Stats.NewItems += newLinks
		res.Notes = append(res.Notes, fmt.Sprintf("%d 个引擎，%d 条结果，新链接 %d，失败引擎 %d", len(outs), found, newLinks, failed))
	}
	if res.Stats.Candidates == 0 && res.ZeroReason == "" {
		res.ZeroReason = sources.ZeroNoUpdates
	}
	return res, nil
}

// topicFromTitle is the work name used as a harvesting keyword.
func topicFromTitle(t string) string { return textsearch.HarvestTopic(t) }
