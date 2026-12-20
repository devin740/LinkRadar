package db

import (
	"context"
	"errors"

	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only the migration owner can claim an empty database under migrateLockID.
// The marker also prevents accidentally restarting a demo as a regular worker.
func CheckMode(ctx context.Context, pool *pgxpool.Pool, demo bool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	return checkMode(ctx, conn, demo, false)
}

func checkMode(ctx context.Context, c *pgxpool.Conn, demo, init bool) error {
	var marked bool
	if err := c.QueryRow(ctx, `SELECT to_regclass('public.lr_demo_only_v1') IS NOT NULL`).Scan(&marked); err != nil {
		return err
	}
	if marked == demo {
		return nil
	}
	if demo && init {
		var empty bool
		if err := c.QueryRow(ctx, `SELECT current_schema()='public' AND NOT EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname <> 'information_schema')`).Scan(&empty); err != nil {
			return err
		}
		if empty {
			_, err := c.Exec(ctx, `CREATE TABLE public.lr_demo_only_v1 ()`)
			return err
		}
	}
	return errors.New("database mode mismatch: demo requires its own empty database initialized by migrate")
}

func SeedDemo(ctx context.Context, pool *pgxpool.Pool) error {
	if err := CheckMode(ctx, pool, true); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, row := range [][4]string{
			{"island1", "Treasure Island (Robert Louis Stevenson, 1883) Chapter 1", "book", "valid"},
			{"island2", "Treasure Island (Robert Louis Stevenson, 1883) Chapter 2", "book", "restricted"},
			{"atlas1", "Orbit Atlas v1.0 Linux x64", "software", "unchecked"},
			{"atlas2", "Orbit Atlas v2.0 Linux x64", "software", "valid"},
			{"island3", "金银岛 · 宝島 · Treasure Island", "book", "valid"},
		} {
			_, err := tx.Exec(ctx, `WITH item AS (
 INSERT INTO resources(title,category,origin_source,origin_key,is_test_data,meta,search_tsv)
 VALUES($1,$2, 'demo',$3,true,CASE WHEN $2='software' THEN
 jsonb_build_object('title_language','en','project','demo/orbit-atlas','platform','linux','arch','x64','version',split_part($1,' ',3))
 ELSE '{"title_language":"en"}'::jsonb END,array_to_tsvector($4::text[])) ON CONFLICT DO NOTHING RETURNING id)
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state,checked_at)
 SELECT id,'direct',$3,'https://demo.invalid/'||$3,'https://demo.invalid/'||$3,$5,CASE WHEN $5<>'unchecked' THEN now() END FROM item`, row[1], row[2], row[0], textsearch.DocTokens(row[1]), row[3])
			if err != nil {
				return err
			}
		}
		return nil
	})
}
