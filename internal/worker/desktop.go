package worker

import (
	"context"
	"sync"
	"time"
)

// A single cancellation scope for background requests in one local agent.
// Search, ingestion, local maintenance and the UI keep their own contexts.
type networkScope struct {
	mu             sync.Mutex
	parent, active context.Context
	stop           context.CancelFunc
	resume         chan struct{}
}

func (rt *Runtime) syncNetwork(start context.Context) {
	if !rt.Desktop {
		return
	}
	n := &rt.network
	n.mu.Lock()
	defer n.mu.Unlock()
	if start != nil {
		n.parent = start
	}
	if n.parent == nil {
		return
	}
	ctx, cancel := context.WithTimeout(n.parent, 3*time.Second)
	defer cancel()
	if rt.Settings.Get(ctx).DesktopNetworkPaused {
		if n.resume == nil {
			n.resume = make(chan struct{})
			if n.stop != nil {
				n.stop()
			}
			n.active = nil
		}
	} else if n.active == nil {
		n.active, n.stop = context.WithCancel(n.parent)
		if n.resume != nil {
			close(n.resume)
			n.resume = nil
		}
	}
}

// A paused worker sleeps without claiming (or spending attempts on) jobs.
func (rt *Runtime) networkContext(parent context.Context) context.Context {
	if !rt.Desktop {
		return parent
	}
	for {
		rt.network.mu.Lock()
		active, resume := rt.network.active, rt.network.resume
		rt.network.mu.Unlock()
		if active != nil {
			return active
		}
		select {
		case <-parent.Done():
			return parent
		case <-resume:
		}
	}
}

func (rt *Runtime) jobContext(ctx context.Context, lane string) context.Context {
	switch lane {
	case "ingest", "interactive", "maintenance":
		return ctx
	default:
		return rt.networkContext(ctx)
	}
}
