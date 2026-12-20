// Package sysstat reads host and process metrics. The desktop agent reports
// storage on the volume containing its database, including on APFS.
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
	prevMu  sync.Mutex
	prev    sample
	lastCPU = -1
)

// cpuTimes reads aggregate busy and total jiffies from /proc/stat.
func cpuTimes() (busy, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	return parseCPUTimes(string(b))
}

func parseCPUTimes(stat string) (busy, total uint64, ok bool) {
	line, _, _ := strings.Cut(stat, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	// guest and guest_nice are already included in user and nice.
	for i, v := range f[1:min(9, len(f))] {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += n
		if i != 3 && i != 4 && i != 7 { // idle, iowait, stolen time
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
	path := os.Getenv("LR_STORAGE_PATH")
	if path == "" {
		path = "/"
	}
	s.DiskTotal, s.DiskFree = disk(path)
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			s.Uptime, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	s.CPUPct = -1
	prevMu.Lock()
	defer prevMu.Unlock()
	busy, total, cpuOK := hostTimes(&s)
	rx, tx, netOK := netBytes()
	s.NetRxTotal, s.NetTxTotal = rx, tx
	p := prev
	// Overview, status and the worker may be sampled in the same clock tick.
	// Keep a useful baseline instead of overwriting it on each of those reads.
	if dt := s.At.Sub(p.at); !p.at.IsZero() && dt < 100*time.Millisecond {
		if cpuOK {
			s.CPUPct = lastCPU
		}
		return s
	}
	prev = sample{at: s.At, busy: busy, total: total, rx: rx, tx: tx}
	if !p.at.IsZero() {
		if cpuOK && p.total > 0 && total > p.total && busy >= p.busy && busy-p.busy <= total-p.total {
			s.CPUPct = int((busy - p.busy) * 100 / (total - p.total))
		}
		if dt := s.At.Sub(p.at).Seconds(); netOK && dt > 0.5 && rx >= p.rx && tx >= p.tx {
			s.NetRxRate, s.NetTxRate = float64(rx-p.rx)/dt, float64(tx-p.tx)/dt
		}
	}
	lastCPU = s.CPUPct
	return s
}

func pct(a, b uint64) int {
	if b == 0 {
		return -1
	}
	return int(a * 100 / b)
}

// MemUsedPct and DiskUsedPct are -1 when unknown.
func (s Stats) MemUsedPct() int  { return pct(s.MemTotal-min(s.MemAvail, s.MemTotal), s.MemTotal) }
func (s Stats) DiskUsedPct() int { return pct(s.DiskTotal-min(s.DiskFree, s.DiskTotal), s.DiskTotal) }
func (s Stats) MemUsed() uint64  { return s.MemTotal - min(s.MemAvail, s.MemTotal) }
func (s Stats) DiskUsed() uint64 { return s.DiskTotal - min(s.DiskFree, s.DiskTotal) }

func storageFull(total, free uint64, was bool) bool {
	if total == 0 {
		return was
	}
	// Stop at 95%, resume below 94%. Divide before multiplication for large volumes.
	return free <= total/20 || was && free <= total/100*6+(total%100)*6/100
}
