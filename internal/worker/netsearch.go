package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/jackc/pgx/v5"
	"strings"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// enabledEngines returns the search engines whose sources are enabled and not cooling down.
func (rt *Runtime) enabledEngines(ctx context.Context) []netsearch.Engine {
	rows, err := rt.Pool.Query(ctx, `SELECT id FROM enabled_search_sources WHERE coalesce(cooldown_until <= now(), true)`)
	if err != nil {
		return nil
	}
	on := map[string]bool{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			on[id] = true
		}
	}
	rows.Close()
	all := rt.Engines
	if all == nil {
		all = netsearch.All()
	}
	var out []netsearch.Engine
	for _, e := range all {
		if on[netsearch.SourceID(e.ID())] && (e.ID() != "searxng" || netsearch.SearxReady()) {
			out = append(out, e)
		}
	}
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
	plan := netsearch.NewPlan(kw, "en", lang, cat, "")
	client.Language, client.Background, client.Plan, client.Total = plan.Language, true, &plan, netsearch.Budget(24)
	first, more := plan.Route(engines)
	engines = rt.backgroundEngines(ctx, append(first, more...), plan.Language)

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
		if rep.Engine == "origin" {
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
	engines := a.rt.enabledEngines(ctx)
	if len(topics) == 0 || len(engines) == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
		res.Notes = append(res.Notes, "暂无到期的关键词或没有启用的搜索引擎")
		return res, nil
	}
	for _, kw := range topics {
		engines = a.rt.enabledEngines(ctx)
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
