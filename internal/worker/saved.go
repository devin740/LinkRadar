package worker

import (
	"context"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/jackc/pgx/v5"
)

// Lock subscriptions before consuming changes. Edits, pause and delete serialize
// with this transaction. A dirty receipt and all matches commit together.
func (rt *Runtime) handleSaved(ctx context.Context, j *jobs.Job) (Outcome, error) {
	hide := rt.Settings.Get(ctx).HideAdult
	total := 0
	for range 12 {
		var n int
		err := pgx.BeginFunc(ctx, rt.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT id FROM saved_searches WHERE NOT paused ORDER BY id FOR UPDATE"); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `DELETE FROM saved_dirty WHERE resource_id IN (SELECT resource_id FROM saved_dirty ORDER BY touched,resource_id LIMIT 500 FOR UPDATE SKIP LOCKED) RETURNING resource_id`)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			n = len(ids)
			if n == 0 {
				return nil
			}
			tag, err := tx.Exec(ctx, `INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
 SELECT s.id,s.revision,r.id,true,true FROM saved_searches s CROSS JOIN resources r
 WHERE NOT s.paused AND r.id=ANY($1) AND saved_visible(r,s.criteria,$2)
 ON CONFLICT DO NOTHING`, ids, hide)
			if err != nil {
				return err
			}
			total += int(tag.RowsAffected())
			return fenceJob(ctx, tx, j)
		})
		if err != nil {
			return Outcome{}, err
		}
		if n < 500 {
			break
		}
	}
	return Outcome{State: "succeeded", Result: map[string]int{"new_matches": total}}, nil
}
