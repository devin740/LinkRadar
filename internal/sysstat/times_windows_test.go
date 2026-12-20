package sysstat

import (
	"testing"
	"time"
)

func TestWindowsHostReadings(t *testing.T) {
	Read()
	time.Sleep(150 * time.Millisecond)
	s := Read()
	if s.CPUPct < 0 || s.CPUPct > 100 || s.MemUsedPct() < 0 || s.MemUsedPct() > 100 {
		t.Fatal(s)
	}
	t.Log("CPU", s.CPUPct, "memory", s.MemUsedPct())
}
