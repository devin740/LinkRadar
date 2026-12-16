package web

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/metrics"
)

func TestPublicSourceProjection(t *testing.T) {
	private := []metrics.SourceHealth{
		{Enabled: true, Kind: "search", Name: "private.example", Level: metrics.Good, Daily7d: []int{2}, Created24h: 3},
		{Enabled: true, Kind: "search", Name: "private2", Level: metrics.Serious, Daily7d: []int{1}, Created24h: 1},
		{Enabled: false, Kind: "search", Created24h: 999},
		{Enabled: true, Kind: "native_dht", Name: "DHT"},
	}
	groups := publicSources(private)
	if len(groups) != 2 || groups[0].Level != metrics.Warning || groups[0].Daily7d[0] != 3 || groups[0].Created24h != 4 || groups[1].Name != "DHT" || private[0].Daily7d[0] != 2 {
		t.Fatal(groups)
	}
	o := searchView{Scope: "online", Status: "partial", Progress: json.RawMessage(`{"engines":["private","private2"],"reports":[{"engine":"private","error":"private.example"}]}`), Error: "private.example"}
	o.describe()
	v := ResourceView{Occurrences: []OccurrenceView{{SourceID: "search-private", SourceName: "private", PageURL: "https://private.example", PageIsWeb: true}, {SourceName: "origin"}}}
	v.publicOccurrences()
	b, _ := json.Marshal([]any{o, groups, v.Occurrences})
	if o.Sources != "1/2" || strings.Contains(string(b), "private") || !strings.Contains(string(b), "origin") {
		t.Fatal(string(b))
	}
}
