package web

import (
	"context"
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/metrics"
)

// The status page and its JSON API share this projection. Never mutate the
// collector snapshot: admin diagnostics use the same cache.
func publicSources(sources []metrics.SourceHealth) []metrics.SourceHealth {
	var out []metrics.SourceHealth
	groups := map[string]int{}
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		name := "站点采集"
		switch src.Kind {
		case "search", "netsearch":
			name = "联网搜索"
			src.Kind = "netsearch"
		case "directory":
			name = "网站发现"
		case "webcrawl":
			name = "资源采集"
		case "native_dht":
			name = "DHT"
		case "github":
			name = "GitHub"
		case "rss":
			name = "RSS"
		}
		i, ok := groups[name]
		if !ok {
			i = len(out)
			groups[name] = i
			out = append(out, metrics.SourceHealth{Enabled: true, Name: name, Kind: src.Kind, Level: src.Level, LevelText: src.LevelText, Daily7d: make([]int, 7)})
		}
		g := &out[i]
		if g.Level != src.Level {
			g.Level, g.LevelText = metrics.Warning, "部分降级"
		}
		if src.LastSuccess != nil && (g.LastSuccess == nil || src.LastSuccess.After(*g.LastSuccess)) {
			g.LastSuccess = src.LastSuccess
		}
		g.OK24h += src.OK24h
		g.Failed24h += src.Failed24h
		g.Partial24h += src.Partial24h
		g.Created24h += src.Created24h
		for day, n := range src.Daily7d {
			if day < len(g.Daily7d) {
				g.Daily7d[day] += n
			}
		}
	}
	return out
}

func (s *Server) searchHosts(ctx context.Context) map[string]bool {
	hosts := map[string]bool{}
	rows, err := s.Pool.Query(ctx, `SELECT base_url FROM sources WHERE kind='search' AND base_url<>''`)
	if err != nil {
		return hosts
	}
	defer rows.Close()
	for rows.Next() {
		var base string
		if rows.Scan(&base) != nil {
			continue
		}
		if u, err := url.Parse(base); err == nil && u.Host != "" {
			hosts[crawler.HostKey(u)] = true
		}
	}
	return hosts
}

func (v *ResourceView) publicOccurrences() {
	for i, o := range v.Occurrences {
		if strings.HasPrefix(o.SourceID, "search-") || o.SourceID == "netsearch" {
			v.Occurrences[i] = OccurrenceView{SourceName: "联网搜索", FirstSeen: o.FirstSeen}
		}
	}
}
