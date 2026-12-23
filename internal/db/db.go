// Package db holds the connection pool and the migration runner.
package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/migrations"
)

// Connect opens a pool, retrying while the database is starting up.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 20
	cfg.MaxConnIdleTime = 5 * time.Minute
	var pool *pgxpool.Pool
	delay := time.Second
	for attempt := 1; ; attempt++ {
		pool, err = pgxpool.NewWithConfig(ctx, cfg)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				return pool, nil
			}
			pool.Close()
		}
		if attempt >= 30 {
			return nil, fmt.Errorf("database unavailable after %d attempts: %w", attempt, err)
		}
		slog.Warn("database not ready, retrying", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		if delay < 10*time.Second {
			delay *= 2
		}
	}
}

const migrateLockID = 7731001

// Permit Git's Windows checkout convention without rewriting any applied receipt.
// New databases store the LF hash so a backup can move between operating systems.
func migrationHashes(body []byte) (string, string) {
	lf := bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
	crlf := bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
	return fmt.Sprintf("%x", sha256.Sum256(lf)), fmt.Sprintf("%x", sha256.Sum256(crlf))
}

// Migrate applies embedded migrations in order under an advisory lock. It refuses to run if
// an already-applied migration file has changed (checksum mismatch).
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	return MigrateMode(ctx, pool, false)
}

func MigrateMode(ctx context.Context, pool *pgxpool.Pool, demo bool) ([]string, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateLockID); err != nil {
		return nil, err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrateLockID)

	if err := checkMode(ctx, conn, demo, true); err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return nil, err
	}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	applied := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v, c string
		if err := rows.Scan(&v, &c); err != nil {
			return nil, err
		}
		applied[v] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Recognize only the exact shipped SQL (including Windows line endings)
	// and its exact site-neutral replacement. Never accept an arbitrary rewrite.
	for _, entry := range retiredMigrations {
		for v, h := range applied {
			if !strings.HasPrefix(v, entry.name[:5]) || (h != entry.lf && h != entry.crlf) {
				continue
			}
			data, e := migrations.FS.ReadFile(entry.name + ".sql")
			if e != nil {
				return nil, e
			}
			current, _ := migrationHashes(data)
			if current != entry.replacement {
				return nil, fmt.Errorf("migration %s checksum mismatch", entry.name)
			}
			if _, e = conn.Exec(ctx, `UPDATE schema_migrations SET version=$1,checksum=$2 WHERE version=$3 AND checksum=$4`, entry.name, current, v, h); e != nil {
				return nil, e
			}
			delete(applied, v)
			applied[entry.name] = current
		}
	}
	for v := range applied {
		if _, found := slices.BinarySearch(names, v+".sql"); !found {
			return nil, fmt.Errorf("unknown migration %s", v)
		}
	}
	var done []string
	for _, name := range names {
		body, err := migrations.FS.ReadFile(name)
		if err != nil {
			return nil, err
		}
		checksum, windowsChecksum := migrationHashes(body)
		version := strings.TrimSuffix(name, ".sql")
		if prev, ok := applied[version]; ok {
			if prev != checksum && prev != windowsChecksum {
				return done, fmt.Errorf("migration %s was modified after being applied (checksum mismatch)", version)
			}
			continue
		}
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(body)); err != nil {
				return fmt.Errorf("apply %s: %w", version, err)
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1,$2)`, version, checksum)
			return err
		})
		if err != nil {
			return done, err
		}
		done = append(done, version)
	}
	return done, nil
}

// Pending reports migrations not yet applied (used by health checks and `linkradar check`).
func Pending(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	names, _ := fs.Glob(migrations.FS, "*.sql")
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, err
	}
	applied := map[string]bool{}
	if exists {
		rows, err := pool.Query(ctx, `SELECT version FROM schema_migrations`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v string
			_ = rows.Scan(&v)
			applied[v] = true
		}
		rows.Close()
	}
	var out []string
	for _, n := range names {
		if v := strings.TrimSuffix(n, ".sql"); !applied[v] {
			out = append(out, v)
		}
	}
	return out, nil
}
