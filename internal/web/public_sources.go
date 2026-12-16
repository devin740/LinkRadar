package web

import (
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/netsearch"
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
		case "webcrawl":
			name = "全网爬虫"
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

var searchHosts = func() map[string]bool {
	hosts := map[string]bool{}
	for _, e := range netsearch.All() {
		if u, err := url.Parse(e.Home()); err == nil {
			hosts[crawler.HostKey(u)] = true
		}
	}
	return hosts
}()

func (v *ResourceView) publicOccurrences() {
	for i, o := range v.Occurrences {
		if strings.HasPrefix(o.SourceID, "search-") || o.SourceID == "netsearch" {
			v.Occurrences[i] = OccurrenceView{SourceName: "联网搜索", FirstSeen: o.FirstSeen}
		}
	}
}
