package netsearch

import (
	"encoding/json"
	"testing"

	"github.com/devin740/LinkRadar/internal/fetch"
)

func TestEditionOrigins(t *testing.T) {
	hits, err := paperHits([]byte(`<feed><entry><id>http://arxiv.org/abs/2211.00123v2</id><title>Machine Learning</title>
 <link type="application/pdf" href="https://arxiv.org/pdf/2211.00123v2"/></entry>
 <entry><id>http://arxiv.org/abs/2211.00123v3</id><title>Mismatch</title><link type="application/pdf" href="https://arxiv.org/pdf/2211.00123v2"/></entry></feed>`))
	if err != nil || len(hits) != 1 || hits[0].Title != "Machine Learning" {
		t.Fatal(hits, err)
	}
	var f audioFeed
	if err = json.Unmarshal([]byte(`{"books":[{"title":"Treasure Island","language":"English","url_librivox":"https://librivox.org/treasure-island/","url_zip_file":"https://archive.org/compress/treasureisland_librivox/formats=64KBPS MP3&file=/treasureisland_librivox.zip"},{"title":"Invalid","url_librivox":"https://librivox.org/book/","url_zip_file":"https://example.org/download/id/a.zip"}]}`), &f); err != nil {
		t.Fatal(err)
	}
	if got := audioHits(f); len(got) != 1 || len(got[0].Meta.Languages) != 1 || got[0].Meta.Languages[0].Language != "en" {
		t.Fatal(got)
	}
	plan := NewPlan("金银岛", "zh", "", "", "")
	if got := plan.ForEngine("librivox"); len(got) != 1 || got[0].Text != "Treasure Island" {
		t.Fatal(got)
	}
}

func TestAudioCatalogEmptyAndFailedRequests(t *testing.T) {
	missing := &fetch.Error{Kind: fetch.KindNotFound, Status: 404}
	r := &fetch.Response{Status: 404, Body: []byte(`{"error":"Audiobooks could not be found"}`)}
	if h, err := audioResponse(r, missing); err != nil || len(h) != 0 {
		t.Fatal(h, err)
	}
	r.Body = []byte("404 page not found")
	if _, err := audioResponse(r, missing); err != missing {
		t.Fatal("masked invalid endpoint", err)
	}
	if _, err := audioResponse(nil, missing); err != missing {
		t.Fatal("masked failure", err)
	}
}
