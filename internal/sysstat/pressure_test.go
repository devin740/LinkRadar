package sysstat

import (
	"math"
	"testing"
)

func TestStorageHysteresis(t *testing.T) {
	// Traverse both boundaries, including the two different states at 94%.
	paused := false
	for _, c := range []struct {
		used uint64 // hundredths of a percent
		want bool
	}{
		{9400, false}, {9499, false}, {9500, true}, {10000, true},
		{9499, true}, {9401, true}, {9400, true}, {9399, false},
		{9400, false}, {9501, true}, {0, false},
	} {
		paused = storageFull(10000, 10000-c.used, paused)
		if paused != c.want {
			t.Fatalf("used %d/10000: paused=%t, want %t", c.used, paused, c.want)
		}
	}
}

func TestStorageBoundaries(t *testing.T) {
	const huge uint64 = math.MaxUint64 / 100 * 100
	for _, c := range []struct {
		total, free uint64
		was, want   bool
	}{
		{0, 0, false, false}, {0, 0, true, true},
		{101, 5, false, true}, {101, 6, false, false},
		{101, 6, true, true}, {101, 7, true, false},
		{huge, huge / 100 * 6, true, true}, {huge, huge/100*6 + 1, true, false},
	} {
		if storageFull(c.total, c.free, c.was) != c.want {
			t.Fatal(c)
		}
	}
}

func TestHostCPUTimes(t *testing.T) {
	for _, c := range []struct {
		input       string
		busy, total uint64
		ok          bool
	}{
		{"cpu 30 10 5 40 3 2 4 6 20 1\ncpu0 1 2 3 4", 51, 100, true},
		{"cpu 10 0 20 70", 30, 100, true},
		{"cpu0 1 2 3 4", 0, 0, false},
		{"cpu 1 foo 3 4", 0, 0, false},
	} {
		if busy, total, ok := parseCPUTimes(c.input); busy != c.busy || total != c.total || ok != c.ok {
			t.Fatalf("sample %q: got %d/%d ok=%t", c.input, busy, total, ok)
		}
	}
}
