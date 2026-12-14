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
	"sync"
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
	// Measured between two consecutive reads in this process (-1 / 0 until the second read).
	CPUPct     int     `json:"cpu_pct"`     // host CPU busy %, all cores
	NetRxRate  float64 `json:"net_rx_rate"` // bytes/s received (this container's interfaces)
	NetTxRate  float64 `json:"net_tx_rate"` // bytes/s sent
	NetRxTotal uint64  `json:"net_rx_total"`
	NetTxTotal uint64  `json:"net_tx_total"`
	Uptime     float64 `json:"uptime"` // host uptime, seconds
}

type sample struct {
	at          time.Time
	busy, total uint64
	rx, tx      uint64
}

var (
	prevMu sync.Mutex
	prev   sample
)

// cpuTimes reads aggregate busy and total jiffies from /proc/stat.
func cpuTimes() (busy, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i != 3 && i != 4 { // idle, iowait
			busy += n
		}
	}
	return busy, total, true
}

// netBytes sums received/sent bytes of all non-loopback interfaces.
func netBytes() (rx, tx uint64, ok bool) {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		name, rest, found := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !found || name == "lo" {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(f[0], 10, 64)
		t, _ := strconv.ParseUint(f[8], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx, true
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
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			s.Uptime, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	s.CPUPct = -1
	busy, total, cpuOK := cpuTimes()
	rx, tx, netOK := netBytes()
	s.NetRxTotal, s.NetTxTotal = rx, tx
	prevMu.Lock()
	p := prev
	prev = sample{at: s.At, busy: busy, total: total, rx: rx, tx: tx}
	prevMu.Unlock()
	if !p.at.IsZero() {
		if cpuOK && total > p.total && busy >= p.busy {
			s.CPUPct = int((busy - p.busy) * 100 / (total - p.total))
		}
		if dt := s.At.Sub(p.at).Seconds(); netOK && dt > 0.5 && rx >= p.rx && tx >= p.tx {
			s.NetRxRate, s.NetTxRate = float64(rx-p.rx)/dt, float64(tx-p.tx)/dt
		}
	}
	return s
}

// CPUOrLoadPct is the measured CPU busy % when known, else the 1-minute load per core.
func (s Stats) CPUOrLoadPct() int {
	if s.CPUPct >= 0 && !s.At.IsZero() && s.Uptime > 0 {
		return s.CPUPct
	}
	if l := s.LoadPct(); l > 100 {
		return 100 // load beyond the core count: saturated
	} else {
		return l
	}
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
