package crawler

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// The container may have a fractional core. Never try to raise its quota or
// slow the entire web server with GOMAXPROCS. Gate new frontier leases only.
func cpuCapacity(maximum string) float64 {
	cores := float64(runtime.NumCPU())
	if f := strings.Fields(maximum); len(f) == 2 {
		quota, _ := strconv.ParseFloat(f[0], 64)
		period, _ := strconv.ParseFloat(f[1], 64)
		if quota > 0 && period > 0 {
			cores = min(cores, quota/period)
		}
	}
	return cores
}

type crawlPace struct {
	workers, target        int
	capacity               float64
	read                   func(context.Context) int
	sampled, changed, next time.Time
	used                   time.Duration
	pressure               int
}

func newPace(workers int, read func(context.Context) int) *crawlPace {
	raw, _ := os.ReadFile("/sys/fs/cgroup/cpu.max")
	return &crawlPace{workers: workers, read: read, capacity: cpuCapacity(string(raw)), target: 50}
}

// Called under the claim mutex. Short CPU bursts are allowed to finish;
// a busy worker gives time back before starting more background work.
func (p *crawlPace) refresh(ctx context.Context, now time.Time) {
	if now.Sub(p.changed) >= 5*time.Second {
		if p.read != nil {
			switch v := p.read(ctx); v {
			case 20, 50, 80:
				p.target = v
			default:
				p.target = 50
			}
		}
		p.changed = now
	}
	if now.Sub(p.sampled) < time.Second {
		return
	}
	cpu := workerCPU()
	if !p.sampled.IsZero() && cpu >= p.used {
		busy := 100 * float64(cpu-p.used) / (p.capacity * float64(now.Sub(p.sampled)))
		if busy > float64(p.target) {
			p.pressure = min(3, p.pressure+1)
		} else if busy < float64(p.target)*.9 {
			p.pressure = max(0, p.pressure-1)
		}
	}
	p.used, p.sampled = cpu, now
}

func (p *crawlPace) limits() (int, time.Duration) {
	// Also scale I/O-bound crawls, where CPU alone never reaches the target.
	slots := (p.workers*p.target + 79) / 80
	spacing := time.Second * 80 / time.Duration(p.target*p.workers*2)
	// CPU samples also include unrelated jobs in this process. Even under
	// sustained pressure, keep independent I/O in flight and throttle new
	// leases by spacing. A single slow site should not serialize every lane.
	return max((slots+2)/3, slots>>p.pressure), spacing << p.pressure
}
