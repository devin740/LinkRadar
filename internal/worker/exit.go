package worker

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"golang.org/x/net/publicsuffix"
	"sync"
	"syscall"
	"time"
)

type signals struct {
	sync.Mutex
	first time.Time
	host  string
	state string
}

func (d *signals) observe(now time.Time, host string, err error, proxy bool) string {
	d.Lock()
	defer d.Unlock()
	if err == nil {
		d.state = "online"
		d.first = time.Time{}
		return d.state
	}
	// A failed IPv6 route or a single blocked domain is not an outage.
	// Any completed HTTP exchange proves this round had connectivity.
	if proxy || d.state == "online" || host == "" {
		return d.state
	}
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) {
		if base, e := publicsuffix.EffectiveTLDPlusOne(host); e == nil {
			host = base
		}
		if d.first.IsZero() || now.Sub(d.first) > 5*time.Second {
			d.first = now
			d.host = host
		} else if host != d.host {
			d.state = "offline"
		}
	}
	return d.state
}
func (rt *Runtime) route() string {
	proxy, mode := rt.Fetch.ProxyInfo()
	return fmt.Sprintf("%x", sha256.Sum256([]byte(proxy+mode)))
}
func (rt *Runtime) reportExit(ctx context.Context, stamp int64, route, state string) error {
	if state == "" {
		state = "unknown"
	}
	if rt.route() != route {
		return nil
	}
	_, err := rt.Pool.Exec(ctx, `INSERT INTO search_exits(worker,route,stamp,state) VALUES($1,$2,$3,$4) ON CONFLICT(worker) DO UPDATE SET route=excluded.route,stamp=excluded.stamp,state=excluded.state,checked=clock_timestamp(),recheck=false WHERE search_exits.stamp<excluded.stamp`, rt.Owner, route, stamp, state)
	return err
}

// MonitorExit shares a keyword-free recovery check across browser sessions.
func (rt *Runtime) MonitorExit(ctx context.Context) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	next := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		network := rt.networkContext(ctx)
		if network.Err() != nil {
			continue
		}
		var requested bool
		if rt.Pool.QueryRow(ctx, `SELECT recheck FROM search_exits WHERE worker=$1 AND state='offline'`, rt.Owner).Scan(&requested) != nil {
			continue
		}
		if !requested && time.Now().Before(next) {
			continue
		}
		var stamp int64
		if rt.Pool.QueryRow(ctx, "select nextval('search_stamp')").Scan(&stamp) != nil {
			continue
		}
		route := rt.route()
		pctx, cancel := context.WithTimeout(network, 2*time.Second)
		state := ""
		if rt.Probe != nil {
			state = rt.Probe(pctx)
		} else {
			var d signals
			proxy, _ := rt.Fetch.ProxyInfo()
			pctx = fetch.Observe(pctx, func(h string, err error) { state = d.observe(time.Now(), h, err, proxy != "") })
			i := 0
			for _, e := range rt.EnabledEngines(pctx) {
				home := e.Home()
				if e.ID() == "origin" {
					for _, page := range netsearch.OriginProbes(pctx, rt.Pool) {
						if i >= 2 || state == "online" {
							break
						}
						i++
						_, _ = rt.Fetch.PublicOnly().Do(pctx, page, fetch.Options{Method: "HEAD", NoRedirect: true, RequestInterval: time.Second, MaxWait: time.Second})
					}
					continue
				}
				if home == "" {
					continue
				}
				if i >= 2 || state == "online" {
					break
				}
				i++
				_, _ = rt.Search.Do(pctx, "HEAD", home, nil, nil)
			}
		}
		cancel()
		if network.Err() != nil {
			continue
		}
		if state == "" {
			state = "unknown"
		}
		_ = rt.reportExit(ctx, stamp, route, state)
		next = time.Now().Add(5 * time.Second)
	}
}
