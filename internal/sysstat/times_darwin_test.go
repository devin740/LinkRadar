package sysstat

import (
	"testing"
	"time"
)

func TestMacHostCounters(t *testing.T) {
	t.Setenv("LR_STORAGE_PATH", t.TempDir())
	Read()
	time.Sleep(650 * time.Millisecond)
	s := Read()
	if s.CPUPct < 0 || s.CPUPct > 100 || s.MemTotal == 0 || s.MemAvail > s.MemTotal ||
		s.DiskTotal == 0 || s.DiskFree > s.DiskTotal || s.Uptime <= 0 {
		t.Fatalf("host readings unavailable: %+v", s)
	}
	if next := Read(); next.CPUPct < 0 {
		t.Fatal("rapid refresh lost previous sample")
	}
}
