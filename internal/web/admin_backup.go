package web

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/sysstat"
)

// backupState is the in-process status of a backup started from the admin page.
type backupState struct {
	mu      sync.Mutex
	running bool
	started time.Time
	lastErr string
	lastOK  string
}

func (s *Server) adminBackups(w http.ResponseWriter, r *http.Request) {
	s.bk.mu.Lock()
	running, started, lastErr, lastOK := s.bk.running, s.bk.started, s.bk.lastErr, s.bk.lastOK
	s.bk.mu.Unlock()
	var dbSize int64
	_ = s.Pool.QueryRow(r.Context(), `SELECT pg_database_size(current_database())`).Scan(&dbSize)
	s.render(w, r, "admin_backups", "数据备份", map[string]any{
		"List": backup.List(), "Available": backup.Available(), "Dir": backup.Dir(), "Free": backup.DiskFree(), "DBSize": dbSize,
		"Running": running, "Started": &started, "LastErr": lastErr, "LastOK": lastOK, "S": s.Settings.Get(r.Context()),
	})
}

func (s *Server) adminBackupsUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	msg := ""
	switch r.FormValue("action") {
	case "run":
		if state := sysstat.StorageSnapshot(ctx, s.Pool, s.Settings.Get(ctx), false, false); state.Paused {
			msg = state.Reason + "，暂不能创建备份"
			break
		}
		if ctx.Value(workbenchDevice{}) != nil {
			if _, _, err := jobs.Enqueue(ctx, s.Pool, jobs.Spec{Kind: "backup", Lane: jobs.LaneMaintenance, DedupeKey: "backup:manual", MaxAttempts: 1}); err != nil {
				http.Error(w, "backup", 503)
				return
			}
			msg = "备份已加入任务队列"
			break
		}
		s.bk.mu.Lock()
		if s.bk.running {
			s.bk.mu.Unlock()
			msg = "已有备份在进行"
			break
		}
		s.bk.running, s.bk.started, s.bk.lastErr = true, time.Now(), ""
		s.bk.mu.Unlock()
		go func() {
			info, err := backup.Run(context.Background(), s.Pool, s.Cfg.DatabaseURL, "manual")
			s.bk.mu.Lock()
			defer s.bk.mu.Unlock()
			s.bk.running = false
			if err != nil {
				s.bk.lastErr = err.Error()
				return
			}
			s.bk.lastOK = fmt.Sprintf("%s（%.1f MB）", info.Name, float64(info.Size)/(1<<20))
			s.event(context.Background(), "backup_done", "", "手动备份完成："+info.Name, nil)
		}()
		http.Redirect(w, r, "/admin/backups", http.StatusSeeOther)
		return
	case "delete":
		if r.FormValue("confirm_delete") != "yes" {
			msg = "请先核对文件和预计释放空间，勾选后再删除"
			break
		}
		if err := backup.Delete(r.FormValue("name")); err != nil {
			rejectFlash(w, r, "/admin/backups", "删除失败："+err.Error())
			return
		} else {
			msg = "已删除 " + r.FormValue("name")
		}
	case "settings":
		st := s.Settings.Get(ctx)
		st.BackupAuto = r.FormValue("backup_auto") == "on"
		st.BackupIntervalHours = atoiDefault(r.FormValue("backup_interval_hours"), st.BackupIntervalHours)
		st.BackupKeep = atoiDefault(r.FormValue("backup_keep"), st.BackupKeep)
		if _, err := s.Settings.SaveFields(ctx, st, "backup_auto", "backup_interval_hours", "backup_keep"); err != nil {
			rejectFlash(w, r, "/admin/backups", "保存失败："+err.Error())
			return
		} else {
			msg = "已保存自动备份设置"
		}
	default:
		rejectFlash(w, r, "/admin/backups", "未知操作")
		return
	}
	redirectFlash(w, r, "/admin/backups", msg)
}

func (s *Server) adminBackupDownload(w http.ResponseWriter, r *http.Request) {
	p, ok := backup.Path(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("name")+`"`)
	http.ServeFile(w, r, p)
}
