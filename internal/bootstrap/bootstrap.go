package bootstrap

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/jackc/pgx/v5/pgxpool"
	"log/slog"
)

// Initialize intentionally leaves creation of login accounts to the server CLI or explicit web setup.
func Initialize(ctx context.Context, pool *pgxpool.Pool) error {
	done, err := db.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	slog.Info("migrations applied", "new", done)
	n, err := seed.Sources(ctx, pool)
	if err != nil {
		return err
	}
	slog.Info("built-in sources seeded", "inserted", n)
	if fixed, err := ingest.RepairSearchVectors(ctx, pool); err != nil {
		return fmt.Errorf("repair search vectors: %w", err)
	} else if fixed > 0 {
		slog.Info("rebuilt missing search vectors", "resources", fixed)
	}

	if n, err := ingest.IndexLanguages(ctx, pool); err != nil {
		return fmt.Errorf("index resource languages: %w", err)
	} else if n > 0 {
		slog.Info("indexed resource languages", "count", n)
	}
	return nil
}
