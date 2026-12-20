package sysstat

import (
	"os"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// Mach uses 32-bit natural_t and integer_t on both arm64 and amd64.
// See osfmk/mach/host_info.h and vm_statistics.h in Apple's XNU sources.
const (
	hostVMInfo      = 2
	hostCPULoadInfo = 3
)

type machSampler struct {
	port  uint32
	stats func(uint32, int32, *uint32, *uint32) int32
	load  func(*float64, int32) int32
}

// Hold one host port for the process lifetime. Obtaining a new send right
// for every refresh would leak port references during background collection.
var mach = sync.OnceValue(func() (m machSampler) {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	var self func() uint32
	for name, target := range map[string]any{
		"mach_host_self": &self, "host_statistics": &m.stats, "getloadavg": &m.load,
	} {
		if sym, err := purego.Dlsym(lib, name); err == nil {
			purego.RegisterFunc(target, sym)
		}
	}
	if self != nil {
		m.port = self()
	}
	return
})

func hostTimes(s *Stats) (uint64, uint64, bool) {
	m := mach()
	if m.load != nil {
		m.load(&s.Load[0], 3)
	}
	if boot, err := unix.SysctlTimeval("kern.boottime"); err == nil {
		s.Uptime = max(0, time.Since(time.Unix(boot.Unix())).Seconds())
	}
	var usage unix.Rusage
	if unix.Getrusage(unix.RUSAGE_SELF, &usage) == nil && usage.Maxrss > 0 {
		s.ProcRSS = uint64(usage.Maxrss)
	}
	if m.stats == nil || m.port == 0 {
		return 0, 0, false
	}
	var vm [64]uint32
	count := uint32(len(vm))
	if m.stats(m.port, hostVMInfo, &vm[0], &count) == 0 && count >= 4 {
		if total, err := unix.SysctlUint64("hw.memsize"); err == nil && total > 0 {
			s.MemTotal = total
			// Free pages include speculative pages. Count inactive pages once.
			s.MemAvail = min(total, (uint64(vm[0])+uint64(vm[2]))*uint64(os.Getpagesize()))
		}
	}
	var ticks [4]uint32 // user, system, idle, nice
	count = uint32(len(ticks))
	if m.stats(m.port, hostCPULoadInfo, &ticks[0], &count) != 0 || count != 4 {
		return 0, 0, false
	}
	busy := uint64(ticks[0]) + uint64(ticks[1]) + uint64(ticks[3])
	return busy, busy + uint64(ticks[2]), true
}
