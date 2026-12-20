package sysstat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Storage struct {
	DB, Indexes, Backups                  int64
	Known, IndexKnown, DataVolume, Paused bool
	Reason                                string
	Week, Month                           string
}
type volume struct{ dev, total, free uint64 }

func sampleVolume(path string) volume {
	id, ok := device(path)
	if !ok {
		return volume{}
	}
	total, free := disk(path)
	return volume{id, total, free}
}

// Reserve is per filesystem. The optional product budget counts the database
// (including indexes) and managed dumps once, even on separate mounts.
func pressure(was bool, paths []string, read func(string) volume, st settings.Settings, usage int64) string {
	seen := map[uint64]bool{}
	for _, path := range paths {
		v := read(path)
		if v.total == 0 {
			if was || path != "/" || st.ReserveMiB > 0 {
				return "无法读取存储卷"
			}
			continue
		}
		if seen[v.dev] {
			continue
		}
		seen[v.dev] = true
		if storageFull(v.total, v.free, was) {
			return "磁盘使用率达到保护阈值"
		}
		reserve := uint64(st.ReserveMiB) << 20
		if was {
			reserve += reserve / 100
		}
		if reserve > 0 && v.free <= reserve {
			return "已达到预留空间"
		}
	}
	if st.BudgetMiB > 0 {
		if usage < 0 {
			return "空间用量暂不可测"
		}
		limit := int64(st.BudgetMiB) << 20
		if was {
			limit -= limit / 100
		}
		if usage >= limit {
			return "已达到空间预算"
		}
	}
	return ""
}

func StorageSnapshot(ctx context.Context, pool *pgxpool.Pool, st settings.Settings, was, detail bool) Storage {
	var s Storage
	paths := []string{"/"}
	dir := backup.Dir()
	// The backup directory is lazily created on the first backup. Until
	// then inspect the volume of its closest existing parent.
	dst := filepath.Clean(dir)
	for {
		_, err := os.Stat(dst)
		if !os.IsNotExist(err) || filepath.Dir(dst) == dst {
			break
		}
		dst = filepath.Dir(dst)
	}
	paths = append(paths, dst)
	if p := os.Getenv("LR_STORAGE_PATH"); p != "" {
		paths = append(paths, p)
		s.DataVolume = sampleVolume(p).total > 0
	}
	usage := int64(-1)
	if detail || st.BudgetMiB > 0 {
		_, e := os.ReadDir(dir)
		if (e == nil || os.IsNotExist(e)) && pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&s.DB) == nil {
			for _, file := range backup.List() {
				s.Backups += file.Size
			}
			usage = s.DB + s.Backups
			s.Known = true
		}
	}
	s.Reason = pressure(was, paths, sampleVolume, st, usage)
	s.Paused = s.Reason != ""
	if !detail {
		return s
	}
	s.IndexKnown = pool.QueryRow(ctx, `SELECT coalesce(sum(pg_indexes_size(relid)),0)::bigint FROM pg_stat_user_tables`).Scan(&s.Indexes) == nil
	trend := func(days int) string {
		var old int64
		var at time.Time
		if !s.Known || pool.QueryRow(ctx, `SELECT sampled_at,db_bytes+backup_bytes FROM storage_samples WHERE day=(now() AT TIME ZONE 'UTC')::date-$1::int`, days).Scan(&at, &old) != nil {
			return "样本不足"
		}
		return forecast(time.Since(at), usage-old, (int64(st.BudgetMiB)<<20)-usage, st.BudgetMiB > 0)
	}
	s.Week, s.Month = trend(7), trend(30)
	return s
}

func forecast(span time.Duration, delta, left int64, budget bool) string {
	if span <= 0 {
		return "样本不足"
	}
	if delta <= 0 {
		return "净增长非正"
	}
	rate := float64(delta) * 24 / span.Hours()
	msg := fmt.Sprintf("+%.2f MiB/天", rate/(1<<20))
	if budget {
		msg += fmt.Sprintf("，约 %.1f 天达到预算", float64(max(0, left))/rate)
	}
	return msg
}

func (s Storage) Record(ctx context.Context, pool *pgxpool.Pool) error {
	if !s.Known || s.Paused {
		return nil
	}
	_, err := pool.Exec(ctx, `INSERT INTO storage_samples VALUES ((now() AT TIME ZONE 'UTC')::date,now(),$1,$2) ON CONFLICT DO NOTHING`, s.DB, s.Backups)
	return err
}
