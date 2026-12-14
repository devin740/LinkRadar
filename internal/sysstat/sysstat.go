// Package sysstat reads coarse resource usage of the host and of this process from /proc and
// statfs (Linux). Inside a container, load average, memory and the root filesystem describe
// the host (Docker shares the kernel and stores containers on the host disk). On other
// systems the host fields stay zero.
package sysstat

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Stats struct {
	At         time.Time  `json:"at"`
	CPUs       int        `json:"cpus"`
	Load       [3]float64 `json:"load"`
	MemTotal   uint64     `json:"mem_total"`
	MemAvail   uint64     `json:"mem_avail"`
	DiskTotal  uint64     `json:"disk_total"`
	DiskFree   uint64     `json:"disk_free"`
	ProcRSS    uint64     `json:"proc_rss"`
	Goroutines int        `json:"goroutines"`
	StartedAt  time.Time  `json:"started_at"`
}

var started = time.Now()

// Read returns current values; missing sources leave fields zero.
func Read() Stats {
	s := Stats{At: time.Now(), CPUs: runtime.NumCPU(), Goroutines: runtime.NumGoroutine(), StartedAt: started}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		for i := 0; i < 3 && i < len(f); i++ {
			s.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	readKB := func(path string, keys map[string]*uint64) {
		fh, err := os.Open(path)
		if err != nil {
			return
		}
		defer fh.Close()
		sc := bufio.NewScanner(fh)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if p, want := keys[k]; ok && want {
				f := strings.Fields(v)
				if len(f) > 0 {
					n, _ := strconv.ParseUint(f[0], 10, 64)
					*p = n * 1024
				}
			}
		}
	}
	readKB("/proc/meminfo", map[string]*uint64{"MemTotal": &s.MemTotal, "MemAvailable": &s.MemAvail})
	readKB("/proc/self/status", map[string]*uint64{"VmRSS": &s.ProcRSS})
	s.DiskTotal, s.DiskFree = disk("/")
	return s
}

func pct(a, b uint64) int {
	if b == 0 {
		return -1
	}
	return int(a * 100 / b)
}

// MemUsedPct, DiskUsedPct and LoadPct are -1 when unknown.
func (s Stats) MemUsedPct() int  { return pct(s.MemTotal-min(s.MemAvail, s.MemTotal), s.MemTotal) }
func (s Stats) DiskUsedPct() int { return pct(s.DiskTotal-min(s.DiskFree, s.DiskTotal), s.DiskTotal) }
func (s Stats) MemUsed() uint64  { return s.MemTotal - min(s.MemAvail, s.MemTotal) }
func (s Stats) DiskUsed() uint64 { return s.DiskTotal - min(s.DiskFree, s.DiskTotal) }
func (s Stats) LoadPct() int {
	if s.CPUs == 0 || s.At.IsZero() {
		return -1
	}
	return int(s.Load[0] * 100 / float64(s.CPUs))
}
