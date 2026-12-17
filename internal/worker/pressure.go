package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/sysstat"
)

func laneCollects(lane string) bool {
	return lane == jobs.LaneBackground || lane == jobs.LaneDHT || lane == jobs.LaneCheck
}

func (rt *Runtime) blocked(lane string) bool {
	// Docker enforces CPU quotas. A busy host must not suspend collection.
	return laneCollects(lane) && rt.diskPaused.Load()
}

// A restart in the 94–95% band should not override a previous disk stop.
// The fresh storage sample always wins outside that band.
func (rt *Runtime) lastDiskPause(ctx context.Context) bool {
	var paused bool
	err := rt.Pool.QueryRow(ctx, `SELECT info->'disk_paused' = 'true'::jsonb
		FROM worker_heartbeats WHERE role='worker' AND info ? 'disk_paused'
		ORDER BY seen_at DESC LIMIT 1`).Scan(&paused)
	return err == nil && paused
}

func (rt *Runtime) updatePressure(ctx context.Context) {
	full := sysstat.StoragePressure(rt.diskPaused.Load())
	if rt.diskPaused.Swap(full) != full {
		slog.WarnContext(ctx, "collection storage guard changed", "paused", full)
	}
}

func (rt *Runtime) monitorPressure(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			rt.updatePressure(ctx)
		}
	}
}
