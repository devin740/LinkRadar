package worker

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"net/url"
	"slices"
	"sync"
	"time"
)

type searchPayload struct {
	TaskID   string `json:"task_id"`
	Language string `json:"language,omitempty"`
}
type searchPlan struct {
	Engines []string                 `json:"engines"`
	Reports []netsearch.EngineReport `json:"reports"`
	Skipped int                      `json:"skipped"`
	Budget  int                      `json:"budget_seconds"`
}

func (p searchPlan) summary() (string, string) {
	good, bad, stored, reason := 0, 0, 0, "source_error"
	for _, r := range p.Reports {
		if r.Error == "" {
			good++
		} else {
			bad++
			reason = r.Error
		}
		stored += r.Stored
	}
	if len(p.Engines) == 0 {
		return "failed", "no_sources"
	}
	if len(p.Reports) < len(p.Engines) {
		reason = "timeout"
		bad++
	}
	if bad == 0 {
		return "completed", ""
	}
	if good+stored > 0 {
		return "partial", reason
	}
	if reason == "timeout" {
		return "timeout", reason
	}
	return "failed", reason
}

const searchFence = ` FROM jobs j WHERE j.id=t.job_id AND j.id=$2 AND j.generation=$3 AND j.state='running' AND j.lease_until>clock_timestamp() AND t.id=$1 AND t.finished_at IS NULL AND t.expires_at>now()`

func (rt *Runtime) handleOnlineSearch(ctx context.Context, j *jobs.Job) (Outcome, error) {
	var p searchPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return Outcome{}, &HandlerError{Err: err}
	}
	st := rt.Settings.Get(ctx)
	var plan searchPlan
	plan.Budget = st.SearchBudgetSeconds
	var stamp int64
	var kw string
	var old, intent []byte
	var query netsearch.Plan
	err := rt.Pool.QueryRow(ctx, `UPDATE search_tasks t SET status='running',generation=$3,updated_at=now()`+searchFence+` RETURNING t.keyword,t.progress,t.intent,nextval('search_stamp')`, p.TaskID, j.ID, j.Generation).Scan(&kw, &old, &intent, &stamp)
	if errors.Is(err, pgx.ErrNoRows) {
		return Outcome{}, nil
	}
	if err != nil {
		return Outcome{}, err
	}
	if err = json.Unmarshal(old, &plan); err != nil {
		return Outcome{}, err
	}
	if err = json.Unmarshal(intent, &query); err != nil {
		return Outcome{}, err
	}
	if query.Version == 0 {
		query = netsearch.NewPlan(kw, p.Language, "", "", "")
	}
	selected := rt.EnabledEngines(ctx)
	if !st.OnlineSearchEnabled {
		selected = nil
	}
	// Retries keep the original shortlist even if recent yields changed.
	if len(plan.Engines) > 0 && query.Sources != nil {
		query.Sources = slices.DeleteFunc(query.Sources, func(id string) bool { return !contains(plan.Engines, id) })
	}
	first, second := query.Route(selected)
	selected = append(first, second...)
	var todo []netsearch.Engine
	done := map[string]bool{}
	for _, r := range plan.Reports {
		done[r.Engine] = true
	}
	initial := len(plan.Engines) == 0
	for _, e := range selected {
		if initial {
			plan.Engines = append(plan.Engines, e.ID())
		}
		if !done[e.ID()] && contains(plan.Engines, e.ID()) {
			todo = append(todo, e)
		}
	}
	if err = rt.Pool.QueryRow(ctx, `SELECT count(*) FROM sources WHERE kind='search' AND (NOT enabled OR cooldown_until>now())`).Scan(&plan.Skipped); err != nil {
		return Outcome{}, err
	}
	data, _ := json.Marshal(plan)
	if tag, err := rt.Pool.Exec(ctx, `UPDATE search_tasks t SET progress=$4`+searchFence, p.TaskID, j.ID, j.Generation, data); err != nil {
		return Outcome{}, err
	} else if tag.RowsAffected() == 0 {
		return Outcome{}, nil
	}
	route := rt.route()
	budget := time.Duration(plan.Budget) * time.Second
	run, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var d signals
	client := *rt.Search
	client.Language = query.Language
	client.Plan = &query
	client.Total = netsearch.Budget(int32(min(72, 42+3*len(todo))))
	proxy, _ := rt.Fetch.ProxyInfo()
	client.Observe = func(host string, err error) {
		// Let concurrent routes finish. A reachable domain rules out an
		// instance-wide outage even if failures raced ahead of it.
		d.observe(time.Now(), host, err, proxy != "")
	}
	// Receipts for a single task already serialize on its database row.
	// Queue here before borrowing a connection or starting a write timeout.
	// Network requests and other tasks remain concurrent.
	var receipts sync.Mutex
	var storeErr error
	start := time.Now()
	emit := func(e netsearch.Engine, hits []netsearch.Hit, rep netsearch.EngineReport) {
		candidates := netsearch.Candidates(e.ID(), hits)
		rep.Candidates = len(candidates)
		batch := searchBatch{report: rep, started: start, hits: hits, plan: query}
		receipts.Lock()
		// Count observed requests once per engine, outside the receipt transaction
		// so even a rolled-back ingestion retains its real network usage.
		if rep.Requests > 0 {
			meter, done := context.WithTimeout(ctx, 2*time.Second)
			_, err := rt.Pool.Exec(meter, `WITH emitted AS (
 UPDATE search_tasks SET requests=requests+$2 WHERE id=$1 RETURNING requests)
 INSERT INTO search_buckets(requests,started) SELECT $2::int,(requests=$2)::int FROM emitted
 ON CONFLICT(bucket,term) DO UPDATE SET requests=search_buckets.requests+excluded.requests,
 started=search_buckets.started+excluded.started`, p.TaskID, rep.Requests)
			done()
			if err != nil {
				storeErr = errors.New("search_storage")
				receipts.Unlock()
				return
			}
		}
		// Large sources can deliver 90+ items at once. Keep the atomic batch
		// and bound its write allowance independently of network timeouts.
		writeBudget := min(24*time.Second, 8*time.Second+time.Duration(len(candidates))*180*time.Millisecond)
		write, stop := context.WithTimeout(ctx, writeBudget)
		defer stop()
		err := rt.commitSearchBatch(write, j, p.TaskID, candidates, &batch)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			storeErr = errors.New("search_storage")
		}
		receipts.Unlock()
		if err != nil {
			return
		}
		for _, r := range batch.committed {
			rt.Pipeline.AfterCommit(write, r)
		}

	}
	// Start all eligible routes together. A few early matches from one
	// index must not suppress the remaining providers, or a slow origin
	// consume the entire deadline before the other sources even start.
	netsearch.Run(run, &client, todo, query.Keywords, min(budget, 18*time.Second), emit)
	if ctx.Err() != nil {
		return Outcome{}, ctx.Err()
	}
	if d.state != "" {
		if err := rt.reportExit(ctx, stamp, route, d.state); err != nil {
			return Outcome{}, err
		}
	}
	if storeErr != nil && j.Attempts < j.MaxAttempts {
		return Outcome{}, storeErr
	}
	if err = rt.Pool.QueryRow(ctx, `SELECT progress FROM search_tasks WHERE id=$1`, p.TaskID).Scan(&data); err != nil {
		return Outcome{}, err
	}
	if err = json.Unmarshal(data, &plan); err != nil {
		return Outcome{}, err
	}
	status, reason := plan.summary()
	scope := "online"
	if storeErr != nil {
		status, reason = "failed", "storage"
		if len(plan.Reports) > 0 {
			status = "partial"
		}
	}
	if !st.OnlineSearchEnabled {
		status, reason = "failed", "disabled"
	}
	if d.state == "offline" {
		var other bool
		if err = rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM search_exits WHERE worker<>$1 AND checked>now()-interval '15 seconds' AND state<>'offline')`, rt.Owner).Scan(&other); err != nil {
			return Outcome{}, err
		}
		if !other {
			status, reason, scope = "failed", "offline", "offline"
		}
	}
	err = pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `UPDATE search_tasks t SET status=$4,reason_code=$5,scope=$6,finished_at=now(),updated_at=now(),
 found=(SELECT count(distinct r.id) FROM search_evidence e JOIN resource_links l ON l.id=e.link_id JOIN resources r ON r.id=l.resource_id WHERE e.task_id=t.id AND l.status='active' AND l.check_state<>'invalid' AND r.status='published' AND NOT ($7 AND r.category='adult'))`+searchFence+` RETURNING t.found`, p.TaskID, j.ID, j.Generation, status, reason, scope, st.HideAdult).Scan(&n); err != nil {
			return err
		}
		if st.ShowHotSearches && (status == "completed" || status == "partial") && !textsearch.ParseFilters(kw).Advanced() {
			if _, err := tx.Exec(ctx, `INSERT INTO hot_minutes(query_key) VALUES($1) ON CONFLICT(bucket,query_key) DO UPDATE SET uses=hot_minutes.uses+1`, topicKey(kw)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO search_queries(query_key,keyword,last_results) VALUES($1,$2,$3) ON CONFLICT(query_key) DO UPDATE SET count=search_queries.count+1,last_results=$3,last_at=now(),keyword=$2`, topicKey(kw), kw, n)
			return err
		}
		return nil
	})
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{State: "succeeded", Result: map[string]string{"status": status, "reason_code": reason}}, nil
}

type searchBatch struct {
	plan      netsearch.Plan
	hits      []netsearch.Hit
	started   time.Time
	report    netsearch.EngineReport
	links     int
	agg       map[string]int
	committed []ingest.ItemResult
}

// A generic download button may point at an installer already filed under
// an unrelated resource. Check the owner of a reused link before attributing
// that owner's title to the current result set. Keep the original observation.
func matchingOriginLinks(ctx context.Context, tx pgx.Tx, ids []int64, observed string, p netsearch.Plan) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT l.id,r.title FROM resource_links l JOIN resources r ON r.id=l.resource_id WHERE l.id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var matches []int64
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		if title == observed || p.MatchesTitle(title) {
			matches = append(matches, id)
		}
	}
	return matches, rows.Err()
}

// commitSearchBatch serializes receipts per task. A repeated delivery must be
// rejected before IngestTx changes occurrences, counters or the visible version.
func (rt *Runtime) commitSearchBatch(write context.Context, j *jobs.Job, taskID string, candidates []ingest.Candidate, batch *searchBatch) error {
	settings := rt.Settings.Get(write)
	rep := &batch.report
	batch.agg = make(map[string]int)
	return pgx.BeginFunc(write, rt.Pool, func(tx pgx.Tx) error {
		var version int64
		var buf []byte
		if err := tx.QueryRow(write, `SELECT t.result_version,t.progress FROM search_tasks t JOIN jobs j ON j.id=t.job_id WHERE t.id=$1 AND j.id=$2 AND j.generation=$3 AND j.state='running' AND j.lease_until>clock_timestamp() AND t.finished_at IS NULL AND t.expires_at>now() FOR UPDATE OF t`, taskID, j.ID, j.Generation).Scan(&version, &buf); err != nil {
			return err
		}
		var next searchPlan
		if err := json.Unmarshal(buf, &next); err != nil {
			return err
		}
		for _, prior := range next.Reports {
			if prior.Engine == rep.Engine {
				return pgx.ErrNoRows
			}
		}
		added := false
		for _, ref := range rep.References {
			adult := rt.Pipeline.Engine().Classify(classify.Input{Title: ref.Title}).Category == "adult"
			if !settings.AutoPublish || settings.HideAdult && adult {
				continue
			}
			tag, err := tx.Exec(write, `INSERT INTO search_references(task_id,version,engine,variant,title,page,rights,adult) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, taskID, version+1, rep.Engine, ref.Variant, ref.Title, ref.Page, ref.Rights, adult)
			if err != nil {
				return err
			}
			added = added || tag.RowsAffected() > 0
		}
		for i, c := range candidates {
			variant := 0
			if i < len(batch.hits) {
				variant = batch.hits[i].Variant
			}
			var host string
			if u, e := url.Parse(c.PageURL); e == nil {
				host = u.Hostname()
			}
			confidence := 0
			if netsearch.International(rep.Engine) && rep.Engine != "searxng" {
				confidence = 1
			}
			batch.links += len(c.Links)
			r, err := rt.Pipeline.IngestTx(write, tx, c)
			if err != nil {
				return err
			}
			batch.agg[r.Status]++
			if r.ResourceID == 0 {
				rep.Rejected++
				continue
			}
			batch.committed = append(batch.committed, r)
			rep.Stored++
			rep.New += r.NewLinks
			if r.Status == "created" {
				rep.Created++
			}
			links := r.LinkIDs
			if rep.Engine == "origin" && r.KnownLinks > 0 {
				links, err = matchingOriginLinks(write, tx, links, c.Title, batch.plan)
				if err != nil {
					return err
				}
			}
			for _, id := range links {
				tag, err := tx.Exec(write, `INSERT INTO search_evidence(task_id,engine,link_id,version,generation,variant,origin_host,confidence) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, taskID, rep.Engine, id, version+1, j.Generation, variant, host, confidence)
				if err != nil {
					return err
				}
				added = added || tag.RowsAffected() > 0
			}
		}
		if added {
			version++
		}
		if err := recordEngineRun(write, tx, batch.started, *rep, len(candidates), batch.links, batch.agg, rep.New); err != nil {
			return err
		}
		var visible int
		if err := tx.QueryRow(write, `SELECT count(distinct r.id) FROM search_evidence e JOIN resource_links l ON l.id=e.link_id JOIN resources r ON r.id=l.resource_id WHERE e.task_id=$1 AND e.engine=$2 AND e.version<=$3 AND l.status='active' AND l.check_state<>'invalid' AND r.status='published' AND NOT r.is_test_data AND NOT ($4 AND r.category='adult')`, taskID, rep.Engine, version, settings.HideAdult).Scan(&visible); err != nil {
			return err
		}
		if err := daily(write, tx, "online", rep.Engine, rep.Language, rep.Category, false, *rep, visible); err != nil {
			return err
		}
		next.Reports = append(next.Reports, *rep)
		buf, _ = json.Marshal(next)
		tag, err := tx.Exec(write, `UPDATE search_tasks t SET progress=$4,result_version=$5,new_links=new_links+$6,updated_at=clock_timestamp()`+searchFence, taskID, j.ID, j.Generation, buf, version, rep.New)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return nil
	})
}
