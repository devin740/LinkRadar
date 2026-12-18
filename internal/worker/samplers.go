package worker

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Resolve only this round's potential samplers. If the query fails, the
// caller must not assume that every router is available.
func (rt *Runtime) coolingSamplers(ctx context.Context, keys []string) ([]string, error) {
	rows, err := rt.Pool.Query(ctx, `SELECT router_key FROM dht_sampler_cooldowns
	WHERE router_key=ANY($1) AND expires_at>floor(extract(epoch FROM now()))::bigint`, keys)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func checkpointSamplers(ctx context.Context, tx pgx.Tx, entries map[string]int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM dht_sampler_cooldowns WHERE expires_at<=floor(extract(epoch FROM now()))::bigint`); err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	keys := make([]string, 0, len(entries))
	until := make([]int64, 0, len(entries))
	for k, v := range entries {
		keys = append(keys, k)
		until = append(until, v)
	}
	_, err := tx.Exec(ctx, `INSERT INTO dht_sampler_cooldowns(router_key,expires_at)
	SELECT * FROM unnest($1::text[],$2::bigint[]) ON CONFLICT(router_key) DO UPDATE
	SET expires_at=greatest(dht_sampler_cooldowns.expires_at,excluded.expires_at)`, keys, until)
	return err
}
