package crawler

import (
	"syscall"
	"time"
)

// GetProcessTimes returns cumulative 100 ns intervals, not dates.
func workerCPU() time.Duration {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var start, end, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &start, &end, &kernel, &user) != nil {
		return 0
	}
	ticks := func(v syscall.Filetime) uint64 { return uint64(v.HighDateTime)<<32 | uint64(v.LowDateTime) }
	return time.Duration(ticks(kernel)+ticks(user)) * 100 * time.Nanosecond
}
