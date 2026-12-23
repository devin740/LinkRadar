package netsearch

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
)

type replay struct {
	id      string
	respond func(string) []Hit
}

func (r replay) ID() string   { return r.id }
func (r replay) Name() string { return r.id }
func (r replay) Home() string { return "https://catalog.example/" }
func (r replay) Search(_ context.Context, _ *Client, kw string) ([]Hit, error) {
	return r.respond(kw), nil
}
func replayHits(t *testing.T, p Plan, e Engine) ([]Hit, []Reference) {
	t.Helper()
	h, r, _, err := searchVariants(t.Context(), &Client{}, e, p)
	if err != nil {
		t.Fatal(err)
	}
	return h, r
}
func TestPublisherReplays(t *testing.T) {
	for _, l := range []string{"en", "ja"} {
		p := NewPlan("Big Buck Bunny", l, "", "", "")
		h, _ := replayHits(t, p, replay{"webtorrent", func(q string) []Hit {
			base, _ := url.Parse("https://webtorrent.io/free-torrents")
			d, _ := goquery.NewDocumentFromReader(strings.NewReader(`<ul><li>Big Buck Bunny <a href="https://webtorrent.io/torrents/bunny.torrent">(torrent file)</a><a href="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567">(magnet link)</a><a href="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567">duplicate</a></li><li><a href="/about">Big Buck Bunny</a></li></ul>`))
			return catalogFiles(base, d, q)
		}})
		if len(h) != 2 || !strings.HasPrefix(h[1].Links[0].URI, "magnet:") {
			t.Fatalf("I01/02 %+v", h)
		}
	}
	p := NewPlan("Ubuntu 24.04 arm64", "zh-CN", "", "", "")
	h, _ := replayHits(t, p, replay{"ubuntu", func(q string) []Hit {
		base, _ := url.Parse("https://cdimage.ubuntu.com/releases/24.04/release/")
		d, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="ubuntu-24.04.3-server-arm64.iso">a</a><a href="ubuntu-24.04-amd64.iso">b</a><a href="ubuntu-24.040-arm64.iso">c</a>`))
		return catalogFiles(base, d, q)
	}})
	if len(h) != 1 {
		t.Fatalf("I03 %+v", h)
	}
	var r release
	if err := json.Unmarshal([]byte(`{"id":1,"tag_name":"v14","assets":[{"id":2,"state":"uploaded","name":"ripgrep-x86_64-pc-windows.zip","browser_download_url":"https://github.com/o/ripgrep/releases/download/v14/ripgrep-x86_64-pc-windows.zip"},{"id":3,"state":"uploaded","name":"ripgrep-arm64-apple-darwin.zip","browser_download_url":"https://github.com/o/ripgrep/releases/download/v14/ripgrep-arm64-apple-darwin.zip"}]}`), &r); err != nil {
		t.Fatal(err)
	}
	p = NewPlan("ripgrep windows x86_64", "en", "", "", "")
	h, _ = replayHits(t, p, replay{"releases", func(q string) []Hit { return releaseHits("o/ripgrep", q, r) }})
	if len(h) != 1 || !strings.Contains(h[0].Title, "windows") {
		t.Fatalf("I04 %+v", h)
	}
	var items []japanItem
	if err := json.Unmarshal([]byte(`[{"id":"sample","common":{"title":"吾輩は猫である","contentsRightsType":["unknown"]}}]`), &items); err != nil {
		t.Fatal(err)
	}
	p = NewPlan("吾輩は猫である", "ja", "", "", "")
	h, refs := replayHits(t, p, replay{"japan", func(q string) []Hit { return japanHits(items) }})
	if len(h) != 0 || len(refs) != 1 {
		t.Fatalf("I05 %+v %+v", h, refs)
	}
	p = NewPlan("夏目漱石", "en", "", "", "")
	p.Sources = []string{"japan"}
	f, _ := p.Route(configuredFixtures())
	if p.Language != "ja" || ByID(f)["japan"] == nil {
		t.Fatal("I06", p)
	}
}
func TestVariants(t *testing.T) {
	for _, term := range []string{"機械学習 データセット", "机器学习 数据集"} {
		p := NewPlan(term, "en", "", "", "")
		var hits []Hit
		e := replay{"archive", func(q string) []Hit {
			return []Hit{{Title: q, Links: []ingest.CandidateLink{{URI: "https://example.org/" + url.PathEscape(q) + ".zip"}}}}
		}}
		reports := Run(t.Context(), &Client{Plan: &p}, []Engine{e}, term, time.Second, func(_ Engine, h []Hit, _ EngineReport) { hits = h })
		if len(hits) != 3 || hits[1].Variant != 1 || len(reports) != 1 || reports[0].Hits != 3 {
			t.Fatalf("I07/08/16 %+v %v", hits, reports)
		}
	}
	p := NewPlan(`"Open Data" -preview`, "en", "", "", "")
	h, _ := replayHits(t, p, replay{"archive", func(q string) []Hit {
		if q != "Open Data" {
			t.Fatal("I09 outbound", q)
		}
		var h []Hit
		for _, title := range []string{"Open Data preview", "open free data", "Open Data"} {
			h = append(h, Hit{Title: title, Links: []ingest.CandidateLink{{URI: "https://example.org/a.zip"}}})
		}
		return h
	}})
	if len(h) != 1 || h[0].Title != "Open Data" {
		t.Fatal("I09", h)
	}
}

func TestReleaseIDs(t *testing.T) {
	id, hits, err := ReleaseAssets("o/tool", []byte(`[{"id":11,"draft":true},{"id":10,"tag_name":"v1","assets":[{"state":"uploaded","id":200,"name":"tool.zip","browser_download_url":"https://github.com/o/tool/releases/download/v1/tool.zip"}]}]`))
	if err != nil || id != 10 || len(hits) != 1 || hits[0].Key != "10-200" {
		t.Fatal(id, hits, err)
	}
}

func TestEntityAndProviderBoundaries(t *testing.T) {
	e := replay{"archive", func(q string) []Hit {
		return []Hit{
			{Title: "ubuntu-24.04 arm64", Links: []ingest.CandidateLink{{URI: "https://example.org/ubuntu-24.04-arm64.iso"}, {URI: "https://example.org/ubuntu-24.04-amd64.iso"}}},
			{Title: "other-24.04 arm64", Links: []ingest.CandidateLink{{URI: "https://example.org/other-24.04-arm64.iso"}}},
		}
	}}
	h, _ := replayHits(t, NewPlan("ubuntu-24.04 arm64", "en", "", "", "direct"), e)
	if len(h) != 1 || len(h[0].Links) != 1 || !strings.Contains(h[0].Title, "ubuntu") {
		t.Fatal(h)
	}
	h, _ = replayHits(t, NewPlan("ubuntu-24.04 arm64", "en", "", "", "magnet"), e)
	if len(h) != 0 {
		t.Fatal(h)
	}
}

func TestI10RepeatedShare(t *testing.T) {
	const share = "https://drive.google.com/file/d/123456789ABCDEF/view?resourcekey=0-test"
	e := replay{"searxng", func(q string) []Hit {
		return []Hit{
			{Title: "Open Course", Links: []ingest.CandidateLink{{URI: share}, {URI: share + "&usp=sharing"}}},
			{Title: "Open Course mirror", Links: []ingest.CandidateLink{{URI: share + "&usp=drive_link"}}},
		}
	}}
	h, _ := replayHits(t, NewPlan("Open Course", "en", "", "", ""), e)
	if len(h) != 1 || len(h[0].Links) != 1 || h[0].Links[0].URI != share {
		t.Fatal("same public share must have one result and retain its access parameter")
	}
}

func TestReusedOriginLink(t *testing.T) {
	p := NewPlan("gta6", "en", "", "", "")
	if p.MatchesTitle("Steam seasonal sale") || p.MatchesTitle("GTA 60") || !p.MatchesTitle("GTA 6 soundtrack") {
		t.Fatal("canonical title mismatch")
	}
}

func TestInteractiveCoverage(t *testing.T) {
	p := NewPlan("GTA6", "en", "", "", "")
	for _, e := range configuredFixtures() {
		p.Sources = append(p.Sources, e.ID())
	}
	a, b := p.Route(configuredFixtures())
	if len(a)+len(b) < 12 || len(p.ForEngine("hashdetail")) != 2 {
		t.Fatalf("missing sources or variants: %v %v", len(a)+len(b), p.Variants)
	}
	for _, title := range []string{"GTA6 Soundtrack", "GTA 6 soundtrack", "GTA.6 OST"} {
		if !titleMatches(title, "gta6") {
			t.Error(title)
		}
	}
	hits, _ := replayHits(t, p, replay{"origin", func(kw string) []Hit {
		var out []Hit
		for _, title := range []string{"GTA 6 soundtrack", "Steam notes", "GTA60"} {
			out = append(out, Hit{Title: title, Content: "GTA6", Links: []ingest.CandidateLink{{URI: "https://example.org/" + url.PathEscape(title) + ".zip"}}})
		}
		return out
	}})
	if len(hits) != 1 || hits[0].Title != "GTA 6 soundtrack" {
		t.Fatalf("%v", hits)
	}
}

func TestNoCrossAssetQualifiers(t *testing.T) {
	p := NewPlan("example 1.2 arm64 linux", "en", "", "", "direct")
	e := replay{"releases", func(string) []Hit {
		return []Hit{{Title: "Example 1.2 linux arm64", Links: []ingest.CandidateLink{
			{URI: "https://example.org/example-1.2-linux.tar.gz"},
			{URI: "https://example.org/example-arm64.zip"},
			{URI: "https://example.org/example-1.20-linux-arm64.zip"},
			{URI: "https://example.org/example-1.2-linux-arm64.zip"},
		}}}
	}}
	hits, _ := replayHits(t, p, e)
	if len(hits) != 1 || len(hits[0].Links) != 1 || !strings.HasSuffix(hits[0].Links[0].URI, "1.2-linux-arm64.zip") {
		t.Fatalf("mixed targets: %v", hits)
	}
}

func TestCloudRoutesFitInteractiveShortlist(t *testing.T) {
	p := NewPlan("GTA6", "zh-CN", "zh", "", "")
	for _, e := range All() {
		p.Sources = append(p.Sources, e.ID())
	}
	a, b := p.Route(All())
	chosen := ByID(append(a, b...))
	if len(chosen) > 15 || chosen["origin"] == nil || chosen["torrentscsv"] == nil || chosen["melost"] == nil || chosen["yunso"] == nil {
		t.Fatalf("unbalanced routes: %v", chosen)
	}
	p.Sources = []string{"origin"}
	a, b = p.Route(All())
	if len(a) != 1 || a[0].ID() != "origin" || len(b) != 0 {
		t.Fatal("broadened consent")
	}
}
