package netsearch

import (
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestUserSearchSources(t *testing.T) {
	for _, raw := range []string{"", "file:///tmp/data", "https://account:secret@search.example", "http://127.0.0.1", "http://[::1]", "http://169.254.169.254/", "https://{q}.example", "https://search.example?q={q}&q={q}", "https://search.example/#q={q}", "unknown https://search.example", "mediajson https://search.example http://localhost/api"} {
		if _, err := ParseSource(raw); err == nil {
			t.Errorf("invalid search endpoint: %s", raw)
		}
	}
	cfg, e := ParseSources("search.example\nsearch.example\nhttps://site.example/search/{q}\n")
	if e != nil || len(cfg) != 2 || cfg[0].URL != "https://search.example?s={q}" || cfg[1].Engine().Home() != "https://site.example" {
		t.Fatalf("%+v %v", cfg, e)
	}
}
func TestSearchPageMatches(t *testing.T) {
	page, err := goquery.NewDocumentFromReader(strings.NewReader(`<article><h2>Example tools</h2><a href="/tools.zip">Example tools</a><a href="/tools.zip">Example tools</a></article><a href="/other.zip">Another album</a><a href="javascript:void(0)">Example tools</a>`))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://catalog.example/find?q=example")
	hits := htmlHits(page, u, "Example")
	if len(hits) != 1 || len(hits[0].Links) != 1 || hits[0].Links[0].URI != "https://catalog.example/tools.zip" {
		t.Fatalf("%+v", hits)
	}
}
