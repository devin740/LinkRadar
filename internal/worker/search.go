package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/netsearch"
)

type searchPayload struct {
	TaskID string `json:"task_id"`
}

// handleOnlineSearch runs one keyword on every enabled search engine in parallel. Each
// engine's results go through the ingest pipeline as soon as that engine answers and are
// linked to the task, so the search page fills in progressively. The job is durable:
// closing the browser does not cancel it.
func (rt *Runtime) handleOnlineSearch(ctx context.Context, j *jobs.Job) (Outcome, error) {
	var p searchPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return Outcome{}, &HandlerError{Err: err}
	}
	var kw string
	if err := rt.Pool.QueryRow(ctx, `SELECT keyword FROM search_tasks WHERE id=$1`, p.TaskID).Scan(&kw); err != nil {
		return Outcome{}, &HandlerError{Err: fmt.Errorf("task: %w", err)}
	}
	engines := rt.enabledEngines(ctx)
	if len(engines) == 0 {
		_, _ = rt.Pool.Exec(ctx, `UPDATE search_tasks SET status='failed', error='没有启用的搜索引擎', finished_at=now(), updated_at=now() WHERE id=$1`, p.TaskID)
		return Outcome{State: "succeeded"}, nil
	}
	budget := time.Duration(rt.Settings.Get(ctx).SearchBudgetSeconds) * time.Second
	sctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	ids := make([]string, len(engines))
	for i, e := range engines {
		ids[i] = e.ID()
	}
	_, _ = rt.Pool.Exec(ctx, `UPDATE search_tasks SET status='running', updated_at=now() WHERE id=$1`, p.TaskID)
	var mu sync.Mutex
	var reports []netsearch.EngineReport
	perEngine := map[string]int{}
	found, newLinks := 0, 0
	progress := func() []byte {
		b, _ := json.Marshal(map[string]any{"engines": ids, "reports": reports, "sources": perEngine, "budget_seconds": int(budget.Seconds())})
		return b
	}
	rt.netsearchIngest(sctx, kw, engines, budget, func(o engineOutcome) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, o.Report)
		perEngine[o.Engine] = o.Found
		found += o.Found
		newLinks += o.New
		for _, id := range o.Results {
			_, _ = rt.Pool.Exec(ctx, `INSERT INTO search_task_results (task_id, resource_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, p.TaskID, id)
		}
		_, _ = rt.Pool.Exec(ctx, `UPDATE search_tasks SET progress=$2, found=$3, new_links=$4, updated_at=now() WHERE id=$1`, p.TaskID, progress(), found, newLinks)
	})
	failed := 0
	errText := ""
	for _, r := range reports {
		if r.Error != "" {
			failed++
			if errText == "" {
				errText = r.Engine + ": " + r.Error
			}
		}
	}
	status := "completed"
	switch {
	case len(reports) == 0 || failed == len(reports):
		status = "failed"
	case len(reports) < len(engines):
		status = "timeout"
	case failed > 0:
		status = "partial"
	}
	_, _ = rt.Pool.Exec(context.Background(), `UPDATE search_tasks SET status=$2, progress=$3, found=$4, new_links=$5, error=$6, finished_at=now(), updated_at=now() WHERE id=$1`,
		p.TaskID, status, progress(), found, newLinks, errText)
	return Outcome{State: "succeeded", Result: map[string]any{"status": status, "found": found}}, nil
}
