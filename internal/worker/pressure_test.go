package worker

import (
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestStorageGuardOnlyStopsCollectionLanes(t *testing.T) {
	rt := &Runtime{}
	for _, paused := range []bool{false, true, false} {
		rt.diskPaused.Store(paused)
		for _, lane := range []string{jobs.LaneDHT, jobs.LaneBackground, jobs.LaneCheck} {
			if rt.blocked(lane) != paused {
				t.Fatalf("lane %s blocked=%t, disk pause=%t", lane, rt.blocked(lane), paused)
			}
		}
		if rt.blocked(jobs.LaneMaintenance) || rt.blocked(jobs.LaneInteractive) {
			t.Fatalf("maintenance and search must remain available with disk pause=%t", paused)
		}
	}
}

func TestStorageRecoveryRespectsManualPause(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	if _, err := db.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,next_run_at)
		VALUES('pressure-test','rss','fixture',true,now())`); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		if err := rt.scheduleTick(ctx); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='discover' AND payload->>'source_id'='pressure-test'`).Scan(&count); err != nil || count != want {
			t.Fatalf("discover jobs=%d, want %d, err=%v", count, want, err)
		}
	}
	rt.diskPaused.Store(true)
	check(0)
	st := rt.Settings.Get(ctx)
	st.CollectionPaused = true
	if _, err := rt.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	rt.diskPaused.Store(false)
	check(0)
	st.CollectionPaused = false
	if _, err := rt.Settings.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	check(1)
	check(1)
}

func TestLastDiskPauseFromWorkerHeartbeat(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	if rt.lastDiskPause(ctx) {
		t.Fatal("new database started paused")
	}
	rt.diskPaused.Store(true)
	rt.heartbeat(ctx)
	if !rt.lastDiskPause(ctx) {
		t.Fatal("restart lost disk pause")
	}
	rt.diskPaused.Store(false)
	rt.heartbeat(ctx)
	if rt.lastDiskPause(ctx) {
		t.Fatal("stale pause after recovery")
	}
}
