package sysstat

import (
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestMultiVolumePolicy(t *testing.T) {
	paths := []string{"/", "backup", "data"}
	vols := map[string]volume{"/": {1, 10000, 9000}, "backup": {1, 10000, 9000}, "data": {2, 10000, 500}}
	sample := func(p string) volume { return vols[p] }
	s := settings.Settings{}
	for _, tt := range []struct {
		was  bool
		free uint64
		want bool
	}{{false, 500, true}, {true, 600, true}, {true, 601, false}, {false, 501, false}} {
		vols["data"] = volume{2, 10000, tt.free}
		if (pressure(tt.was, paths, sample, s, 0) != "") != tt.want {
			t.Fatal(tt)
		}
	}
	delete(vols, "data")
	if pressure(false, paths, sample, s, 0) == "" {
		t.Fatal("missing configured volume")
	}
	vols["data"] = volume{2, 1024 << 20, 120 << 20}
	s.BudgetMiB = 100
	for _, tt := range []struct {
		was  bool
		used int64
		want bool
	}{{false, 100, true}, {true, 99, true}, {true, 98, false}, {false, -1, true}} {
		if (pressure(tt.was, paths, sample, s, tt.used<<20) != "") != tt.want {
			t.Fatal(tt)
		}
	}
	s.ReserveMiB = 120
	vols["/"] = volume{1, 1024 << 20, 300 << 20}
	if pressure(false, paths, sample, s, 0) == "" {
		t.Fatal("reserve")
	}
	if forecast(7*24*time.Hour, 7<<20, 10<<20, true) != "+1.00 MiB/天，约 10.0 天达到预算" || forecast(time.Hour, -1, 1, true) != "净增长非正" {
		t.Fatal("forecast")
	}
}

func TestStorageSampling(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	t.Setenv("LR_BACKUP_DIR", t.TempDir())
	t.Setenv("LR_STORAGE_PATH", t.TempDir())
	st := settings.Settings{}
	s := StorageSnapshot(ctx, pool, st, false, true)
	if !s.Known || s.DB <= 0 || s.Week != "样本不足" {
		t.Fatal(s)
	}
	s.Paused = false
	for range 2 {
		if err := s.Record(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if e := pool.QueryRow(ctx, "select count(*) from storage_samples").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	st.BudgetMiB = 1
	if !StorageSnapshot(ctx, pool, st, false, false).Paused {
		t.Fatal("budget ignored")
	}
}

func TestBudgetMigrationReplay(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	// Only this disposable schema is rolled back. No other migration is edited.
	if _, err := pool.Exec(ctx, `insert into settings(key,value) values ('replay_test','{"kept":true}');
 drop table storage_samples;
 delete from schema_migrations where version='0054_storage_samples'`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		start := time.Now()
		applied, err := db.Migrate(ctx, pool)
		if err != nil || len(applied) != want {
			t.Fatal(applied, err)
		}
		var size int64
		if err := pool.QueryRow(ctx, `select pg_total_relation_size('storage_samples') from settings where key='replay_test' and value->>'kept'='true'`).Scan(&size); err != nil {
			t.Fatal(err)
		}
		t.Logf("applied=%d elapsed=%v bytes=%d", want, time.Since(start), size)
	}
}
