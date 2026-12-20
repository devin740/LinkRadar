package worker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/devin740/LinkRadar/internal/jobs"
)

// handleBackup makes the automatic database backup when one is due (setting 数据备份).
func (rt *Runtime) handleBackup(ctx context.Context, j *jobs.Job) (Outcome, error) {
	st := rt.Settings.Get(ctx)
	manual := j.DedupeKey != nil && *j.DedupeKey == "backup:manual"
	if !manual && (!st.BackupAuto || !backup.Available()) {
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "automatic backup off or pg_dump unavailable"}}, nil
	}
	if last := backup.Latest(); !manual && !last.IsZero() && time.Since(last) < time.Duration(st.BackupIntervalHours)*time.Hour {
		return Outcome{State: "succeeded", Result: map[string]string{"skipped": "not due"}}, nil
	}
	tag := "auto"
	if manual {
		tag = "manual"
	}
	info, err := backup.Run(ctx, rt.Pool, rt.Cfg.DatabaseURL, tag)
	if err != nil {
		rt.Event(ctx, "error", "backup_failed", "", err.Error(), nil)
		return Outcome{}, &HandlerError{Err: err}
	}
	file, err := os.Open(filepath.Join(backup.Dir(), info.Name))
	if err != nil {
		return Outcome{}, err
	}
	h := sha256.New()
	_, err = io.Copy(h, file)
	file.Close()
	if err != nil {
		return Outcome{}, err
	}
	backup.Prune(st.BackupKeep)
	rt.Event(ctx, "info", "backup_done", "", fmt.Sprintf("备份完成：%s（%d MB）", info.Name, info.Size>>20), nil)
	return Outcome{State: "succeeded", Result: map[string]any{"file": info.Name, "bytes": info.Size, "sha256": fmt.Sprintf("%x", h.Sum(nil))}}, nil
}
