package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/devin740/LinkRadar/internal/jobs"
)

// handleBackup makes the automatic database backup when one is due (setting 数据备份).
func (rt *Runtime) handleBackup(ctx context.Context, j *jobs.Job) (Outcome, error) {
	st := rt.Settings.Get(ctx)
	if !st.BackupAuto || !backup.Available() {
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "automatic backup off or pg_dump unavailable"}}, nil
	}
	if last := backup.Latest(); !last.IsZero() && time.Since(last) < time.Duration(st.BackupIntervalHours)*time.Hour {
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "not due"}}, nil
	}
	info, err := backup.Run(ctx, rt.Pool, rt.Cfg.DatabaseURL, "auto")
	if err != nil {
		rt.Event(ctx, "error", "backup_failed", "", err.Error(), nil)
		return Outcome{}, &HandlerError{Err: err}
	}
	backup.Prune(st.BackupKeep)
	rt.Event(ctx, "info", "backup_done", "", fmt.Sprintf("自动备份完成：%s（%d MB）", info.Name, info.Size>>20), nil)
	return Outcome{State: "succeeded", Result: map[string]any{"file": info.Name, "bytes": info.Size}}, nil
}
