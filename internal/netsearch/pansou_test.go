package netsearch

import "testing"

func TestPanSouReferencesOnly(t *testing.T) {
	for _, line := range []string{"pansou https://example.org/api/search", "pansou http://example.org/api/search ValidChannel", "pansou https://example.org/api/search?token=x ValidChannel", "pansou https://127.0.0.1/api/search ValidChannel", "pansou https://example.org/api/search @channel"} {
		if _, err := ParseSource(line); err == nil {
			t.Fatal(line)
		}
	}
	src, err := ParseSource("pansou https://search.example.org/api/search MyChannel")
	if err != nil {
		t.Fatal(err)
	}
	e := src.Engine().(*panSouEngine)
	p := Plan{Keywords: "Atlas", Sources: []string{e.ID()}}
	if len(p.BackgroundPool([]Engine{e})) != 0 {
		t.Fatal("selected in background")
	}
	first, second := p.Route([]Engine{e})
	if len(first)+len(second) != 1 {
		t.Fatal("missing from interactive search")
	}
	if hits, err := e.Search(t.Context(), &Client{Background: true}, "Atlas"); err != nil || hits != nil {
		t.Fatal(err, hits)
	}
	sample := `{"results":[{"message_id":"121","channel":"MYCHANNEL","title":"Atlas https://example.org/test","links":[{"url":"abc"}]},{"message_id":"121","channel":"mychannel","title":"dup"},{"channel":"other","message_id":"122","title":"other"},{"channel":"mychannel","message_id":"../1","title":"path"}]}`
	for _, json := range []string{sample, `{"data":` + sample + `}`} {
		h, err := e.parse([]byte(json))
		if err != nil || len(h) != 1 || !h[0].Reference || len(h[0].Links) > 0 || h[0].Title != "Atlas" || h[0].PageURL != "https://t.me/mychannel/121" {
			t.Fatal(err, h)
		}
	}
}
