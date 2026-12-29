package web

import (
	"context"
	"encoding/json"
	"time"

	"github.com/devin740/LinkRadar/internal/metrics"
)

// Limit persisted state to the same shared aggregates already cached by web.
// Reuse their real sample time. An expired sample triggers the normal refresh
// immediately and can still paint the first page while the scan is running.
func (s *Server) restoreDashboard(ctx context.Context) {
	if s.Pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// Counting large libraries can outlast the live dashboard's freshness
	// window. Only category menus get a longer, timestamped fallback. Keep
	// filtered and unfiltered menus under their original, separate keys.
	rows, err := s.Pool.Query(ctx, `SELECT name,sampled_at,payload FROM dashboard_snapshots
 WHERE sampled_at <= now() AND (sampled_at >= now()-interval '10 minutes'
 OR (name IN ('menu','menu:filtered') AND sampled_at >= now()-interval '24 hours'))`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var at time.Time
		var raw []byte
		if rows.Scan(&name, &at, &raw) != nil {
			return
		}
		var v any
		switch name {
		case "overview:true", "overview:false":
			v = &metrics.Overview{}
		case "menu", "menu:filtered":
			v = &[]MenuItem{}
		case "publishers":
			v = &publisherSnapshot{}
		case "collectsites":
			v = &CollectStats{}
		case "detail":
			v = &metrics.Detail{}
		case "resource-distribution":
			v = &resourceDistribution{}
		default:
			continue
		}
		if json.Unmarshal(raw, v) != nil {
			continue
		}
		switch x := v.(type) {
		case *[]MenuItem:
			if len(*x) != len(sections)+2 {
				continue
			}
			// Even a recent snapshot may predate a first import. Show its
			// timestamp and request a fresh generation on the next read.
			for i := range *x {
				(*x)[i].SnapshotAt = &at
			}
			if time.Since(at) <= menuTTL {
				at = time.Now().Add(-menuTTL - time.Second)
			}
			v = *x
		case *publisherSnapshot:
			if x.Counts == nil || x.Revision != seedRevision(firstPublisherHosts()) {
				continue
			}
			name = "seed-counts:publishers"
			v = x.Counts
		case *CollectStats:
			v = *x
		case *metrics.Overview:
			if x.GeneratedAt.IsZero() || x.Resources == 0 || x.Paused != (name == "overview:true") {
				continue
			}
		case *metrics.Detail:
			if x.GeneratedAt.IsZero() {
				continue
			}
		case *resourceDistribution:
			if x.AsOf.IsZero() || x.All.Total == 0 {
				continue
			}
		}
		ready := make(chan struct{})
		close(ready)
		s.cache.mu.Lock()
		if s.cache.m == nil {
			s.cache.m = make(map[string]*swrEntry)
		}
		if s.cache.m[name] == nil {
			s.cache.m[name] = &swrEntry{v: v, at: at, ready: ready}
		}
		s.cache.mu.Unlock()
	}
}

func (s *Server) saveDashboard(ctx context.Context, name string, at time.Time, v any) {
	if s.Pool == nil || ctx.Err() != nil || at.IsZero() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	// Best effort. The live page must still work during upgrades or on a read-only replica.
	_, _ = s.Pool.Exec(ctx, `INSERT INTO dashboard_snapshots(name,sampled_at,payload) VALUES($1,$2,$3)
 ON CONFLICT(name) DO UPDATE SET sampled_at=excluded.sampled_at,payload=excluded.payload
 WHERE dashboard_snapshots.sampled_at<excluded.sampled_at`, name, at, v)
}
