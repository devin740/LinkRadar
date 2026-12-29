package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/llm"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// ---------------- model-assisted classification (optional) ----------------

func (rt *Runtime) handleClassifyModel(ctx context.Context, j *jobs.Job) (Outcome, error) {
	if !rt.LLM.Enabled() {
		return Outcome{State: "succeeded", Result: "llm disabled"}, nil
	}
	var p struct {
		ResourceID int64 `json:"resource_id"`
	}
	if len(j.Payload) > 0 {
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return Outcome{}, err
		}
	}
	var title, desc, cat string
	var locks []string
	var metaRaw []byte
	if err := rt.Pool.QueryRow(ctx, `SELECT title, description, category, manual_locks, meta FROM resources WHERE id=$1`, p.ResourceID).
		Scan(&title, &desc, &cat, &locks, &metaRaw); err != nil {
		return Outcome{}, &HandlerError{Err: err}
	}
	for _, l := range locks {
		if l == "category" {
			return Outcome{State: "succeeded", Result: "category locked"}, nil
		}
	}
	if cat != classify.Uncategorized {
		return Outcome{State: "succeeded", Result: "already categorized"}, nil
	}
	var meta ingest.Meta
	_ = json.Unmarshal(metaRaw, &meta)
	var files []string
	for i, f := range meta.Files {
		if i >= 20 {
			break
		}
		files = append(files, f.Path)
	}
	var hints []string
	rows, _ := rt.Pool.Query(ctx, `SELECT DISTINCT o.source_category FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id WHERE l.resource_id=$1 AND o.source_category<>'' LIMIT 5`, p.ResourceID)
	for rows != nil && rows.Next() {
		var h string
		_ = rows.Scan(&h)
		hints = append(hints, h)
	}
	if rows != nil {
		rows.Close()
	}
	in := classify.Input{Title: title, Description: desc, SourceHints: hints, UpstreamType: meta.UpstreamType, Files: meta.Files, Profile: meta.Profile}
	hash := classify.HashInput(in)
	version := rt.LLM.Version()
	var res llm.Result
	var cached []byte
	err := rt.Pool.QueryRow(ctx, `SELECT result FROM classify_cache WHERE input_hash=$1 AND version=$2`, hash, version).Scan(&cached)
	if err == nil {
		_ = json.Unmarshal(cached, &res)
	} else {
		// daily budget
		day := "llm_budget:" + time.Now().UTC().Format("2006-01-02")
		var used int
		_ = rt.Pool.QueryRow(ctx, `INSERT INTO integration_state (key, state) VALUES ($1, '{"used":1}')
			ON CONFLICT (key) DO UPDATE SET state = jsonb_build_object('used', coalesce((integration_state.state->>'used')::int,0)+1), updated_at=now()
			RETURNING (state->>'used')::int`, day).Scan(&used)
		if used > rt.Cfg.LLMDailyBudget {
			return Outcome{State: "succeeded", Result: "daily model budget exhausted; left uncategorized"}, nil
		}
		var cats []llm.Category
		crow, _ := rt.Pool.Query(ctx, `SELECT slug, name FROM categories WHERE slug <> 'uncategorized' ORDER BY sort`)
		for crow.Next() {
			var c llm.Category
			_ = crow.Scan(&c.Slug, &c.Name)
			cats = append(cats, c)
		}
		crow.Close()
		res, err = rt.LLM.Classify(ctx, cats, title, desc, hints, files)
		if err != nil {
			// Fallback: stay uncategorized; never block ingestion.
			return Outcome{State: "succeeded", Result: "model failed: " + err.Error()}, nil
		}
		b, _ := json.Marshal(res)
		_, _ = rt.Pool.Exec(ctx, `INSERT INTO classify_cache (input_hash, version, result) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, hash, version, b)
	}
	apply := res.Category != classify.Uncategorized && res.Confidence >= classify.Threshold
	ev, _ := json.Marshal(map[string]any{"model_result": res})
	err = pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO classifications (resource_id, category, tags, confidence, method, version, input_hash, evidence, applied)
			VALUES ($1,$2,$3,$4,'model',$5,$6,$7,$8)`, p.ResourceID, res.Category, nonNil(res.Tags), res.Confidence, version, hash, ev, apply); err != nil {
			return err
		}
		if apply {
			if _, err := tx.Exec(ctx, `UPDATE resources SET category=$2, category_confidence=$3 WHERE id=$1 AND category='uncategorized' AND NOT ('category' = ANY(manual_locks))`,
				p.ResourceID, res.Category, res.Confidence); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	return Outcome{State: "succeeded", Result: res}, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ---------------- reclassify after rule changes ----------------

// Release resource row locks frequently. Collection may need to update the
// same resource while a large library is being reclassified.
const reclassifyBatch = 50

func (rt *Runtime) handleReclassify(ctx context.Context, j *jobs.Job) (Outcome, error) {
	var p struct {
		Target  string  `json:"target"`
		AfterID int64   `json:"after_id"`
		IDs     []int64 `json:"ids"`
	}
	if len(j.Payload) > 0 {
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return Outcome{}, err
		}
	}
	if err := rt.Pipeline.ReloadRules(ctx); err != nil {
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	eng := rt.Pipeline.Engine()
	if len(p.IDs) == 0 && p.AfterID == 0 {
		// a full pass matches works by name: every resource needs its key before the pass
		if err := rt.backfillNameKeys(ctx); err != nil {
			return Outcome{}, &HandlerError{Err: err, Retryable: true}
		}
	}
	v := eng.Version()
	full := len(p.IDs) == 0
	if p.Target != "" && p.Target != v {
		return Outcome{}, nil
	}
	var processed, changed, locked int
	err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
		ids := p.IDs
		var cursor, ceiling int64
		if full {
			if p.Target == "" {
				if _, err := tx.Exec(ctx, `INSERT INTO classifier_progress(target,ceiling) SELECT $1,coalesce(max(id),0) FROM resources ON CONFLICT(singleton) DO UPDATE SET cursor_id=0,ceiling=excluded.ceiling,processed=0,changed=0,locked=0,failures=0,completed_at=null WHERE classifier_progress.target=excluded.target AND classifier_progress.completed_at IS NOT NULL`, v); err != nil {
					return err
				}
			}
			err := tx.QueryRow(ctx, `SELECT cursor_id,ceiling FROM classifier_progress WHERE target=$1 AND completed_at IS NULL FOR UPDATE`, v).Scan(&cursor, &ceiling)
			if err == pgx.ErrNoRows {
				return nil
			}
			if err != nil {
				return err
			}
			if p.Target != "" && cursor != p.AfterID {
				return nil
			}
			rows, err := tx.Query(ctx, `SELECT id FROM resources WHERE id>$1 AND id<=$2 ORDER BY id LIMIT $3`, cursor, ceiling, reclassifyBatch)
			if err != nil {
				return err
			}
			ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
		}
		for _, id := range ids {
			cursor = id
			var old, title, desc, origin, key string
			var tags []string
			var locks []string
			var metaRaw []byte
			if err := tx.QueryRow(ctx, `SELECT title, description, manual_locks, meta,category,tags,origin_source,origin_key FROM resources WHERE id=$1 AND status<>'merged' FOR UPDATE`, id).Scan(&title, &desc, &locks, &metaRaw, &old, &tags, &origin, &key); err != nil {
				if err == pgx.ErrNoRows {
					continue
				}
				return err
			}
			var meta ingest.Meta
			_ = json.Unmarshal(metaRaw, &meta)
			if origin == "webcrawl" && meta.UpstreamType == "release:book" && !contains(locks, "description") {
				updated, err := rt.bookSubjects.Enrich(ctx, tx, key, desc)
				if err != nil {
					return err
				}
				if updated != desc {
					if _, err := tx.Exec(ctx, "UPDATE resources SET description=$2 WHERE id=$1", id, updated); err != nil {
						return err
					}
					desc = updated
				}
			}
			if err := ingest.FillFileHints(ctx, tx, id, &meta); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT DISTINCT o.source_category FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id WHERE l.resource_id=$1 AND o.source_category<>'' ORDER BY 1 LIMIT 10`, id)
			if err != nil {
				return err
			}
			hints, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			lockCat, lockTags := contains(locks, "category"), contains(locks, "tags")
			_, err = ingest.ApplyClassification(ctx, tx, eng, id, classify.Input{Title: title, Description: desc, SourceHints: hints, UpstreamType: meta.UpstreamType, Files: meta.Files, Profile: meta.Profile, NativeDHT: origin == "native-dht" || origin == "dht" || meta.Upstream == "native-dht"}, lockCat, lockTags, false)
			if err != nil {
				return err
			}

			if lockCat || lockTags {
				locked++
			}
			var diff bool
			if err := tx.QueryRow(ctx, `select category<>$2 or tags is distinct from $3::text[] from resources where id=$1`, id, old, tags).Scan(&diff); err != nil {
				return err
			}
			if diff {
				changed++
			}
			processed++
			if err := ingest.UpdateSearchVector(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := fenceJob(ctx, tx, j); err != nil {
			return err
		}
		if !full {
			return nil
		}
		if len(ids) < reclassifyBatch {
			cursor = ceiling
		}
		if _, err := tx.Exec(ctx, `UPDATE classifier_progress SET cursor_id=$1,processed=processed+$2,changed=changed+$3,locked=locked+$4,completed_at=CASE WHEN ceiling<=$1 THEN now() END WHERE target=$5`, cursor, processed, changed, locked, v); err != nil {
			return err
		}
		if cursor < ceiling {
			return queueClassification(ctx, tx, v)
		}
		_, err := tx.Exec(ctx, `INSERT INTO settings(key,value) VALUES('classifier_version',to_jsonb($1::text)) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, v)
		return err
	})
	if err != nil {
		if full {
			_, _ = rt.Pool.Exec(ctx, `update classifier_progress set failures=failures+1 where target=$1 and completed_at is null`, v)
		}
		return Outcome{}, &HandlerError{Err: err, Retryable: true}
	}
	return Outcome{State: "succeeded", Result: map[string]int{"processed": processed, "changed": changed, "locked": locked}}, nil
}

// backfillNameKeys refreshes missing and obsolete work keys before voting.
func (rt *Runtime) backfillNameKeys(ctx context.Context) error {
	var after int64
	for {
		rows, err := rt.Pool.Query(ctx, `SELECT id, title, name_key FROM resources WHERE id > $1 AND status <> 'merged' ORDER BY id LIMIT 1000`, after)
		if err != nil {
			return err
		}
		n := 0
		var ids []int64
		var keys, titles []string
		for rows.Next() {
			var id int64
			var title, oldKey string
			if err := rows.Scan(&id, &title, &oldKey); err != nil {
				rows.Close()
				return err
			}
			n++
			after = id
			if k := textsearch.NameKey(title); k != oldKey {
				titles = append(titles, title)
				ids = append(ids, id)
				keys = append(keys, k)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ids) > 0 {
			if _, err := rt.Pool.Exec(ctx, `UPDATE resources r SET name_key=v.k FROM unnest($1::bigint[], $2::text[], $3::text[]) v(id, k, title) WHERE r.id=v.id AND r.title=v.title AND r.name_key<>v.k`, ids, keys, titles); err != nil {
				return err
			}
		}
		if n == 0 {
			return nil
		}
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// ---------------- retention ----------------

func (rt *Runtime) handleRetention(ctx context.Context, j *jobs.Job) (Outcome, error) {
	st := rt.Settings.Get(ctx)
	stmts := []struct {
		name string
		sql  string
		args []any
	}{
		{"crawl_runs", `DELETE FROM crawl_runs WHERE started_at < now() - $1 * interval '1 day' AND id NOT IN (
			SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY source_id ORDER BY started_at DESC) rn FROM crawl_runs) x WHERE rn <= 50)`, []any{st.RetainRunsDays}},
		{"events", `DELETE FROM events WHERE created_at < now() - $1 * interval '1 day'`, []any{st.RetainEventsDays}},
		// crawl queue: failed/robots-skipped pages are forgotten after 30 days (they may be
		// found and tried again later); robots.txt copies older than a week are refetched anyway
		{"crawl_frontier", `DELETE FROM crawl_frontier WHERE state IN ('failed','skipped') AND fetched_at < now() - interval '30 days'`, nil},
		{"robots_cache", `DELETE FROM robots_cache WHERE fetched_at < now() - interval '7 days'`, nil},
		{"jobs", `DELETE FROM jobs WHERE state IN ('succeeded','partial','cancelled') AND finished_at < now() - $1 * interval '1 day'`, []any{st.RetainJobsDays}},
		{"jobs_failed", `DELETE FROM jobs WHERE state IN ('failed','dead') AND finished_at < now() - interval '30 days'`, nil},
		{"raw_samples", `DELETE FROM raw_samples WHERE id NOT IN (SELECT id FROM raw_samples ORDER BY captured_at DESC LIMIT $1)`, []any{rt.Cfg.RawSampleMaxRows}},
		{"staged_done", `DELETE FROM staged_items WHERE state='done' AND processed_at < now() - interval '3 days'`, nil},
		{"search_buckets", `DELETE FROM search_buckets WHERE bucket<now()-interval '8 days'`, nil},
		{"hot_minutes", `DELETE FROM hot_minutes WHERE bucket<now()-interval '7 days'`, nil},
		{"search_exits", `DELETE FROM search_exits WHERE checked<now()-interval '1 day'`, nil},
		{"offline_intents", `DELETE FROM offline_intents WHERE nonce IN (SELECT nonce FROM offline_intents WHERE expires_at < now() ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)`, nil},
		{"search_tasks", `DELETE FROM search_tasks WHERE id IN (SELECT id FROM search_tasks WHERE expires_at < now() ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)`, nil},
		{"rate_counters", `DELETE FROM rate_counters WHERE window_start < now() - interval '2 hours'`, nil},
		{"sessions", `DELETE FROM sessions WHERE expires_at < now()`, nil},
		{"check_records", `DELETE FROM check_records WHERE checked_at < now() - interval '180 days'`, nil},
		{"idempotency_keys", `DELETE FROM idempotency_keys WHERE created_at < now() - interval '7 days'`, nil},
		{"heartbeats", `DELETE FROM worker_heartbeats WHERE seen_at < now() - interval '7 days'`, nil},
		{"host_throttle", `DELETE FROM host_throttle WHERE next_at < now() - interval '7 days' AND (blocked_until IS NULL OR blocked_until < now())`, nil},
	}
	out := map[string]int64{}
	for _, s := range stmts {
		for range 20 {
			tag, err := rt.Pool.Exec(ctx, s.sql, s.args...)
			if err != nil {
				return Outcome{}, &HandlerError{Err: fmt.Errorf("%s: %w", s.name, err), Retryable: true}
			}
			out[s.name] += tag.RowsAffected()
			if (s.name != "search_tasks" && s.name != "offline_intents") || tag.RowsAffected() < 500 {
				break
			}
		}
	}
	return Outcome{State: "succeeded", Result: out}, nil
}
