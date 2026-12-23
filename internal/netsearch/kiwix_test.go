package netsearch

import (
	"strings"
	"testing"
)

func TestKiwixEditions(t *testing.T) {
	const item = `<entry><title>Wikipedia</title><language>jpn</language>
 <link type="text/html" href="https://browse.library.kiwix.org/content/wikipedia_ja_all_maxi_2026-10" />
 <link rel="http://opds-spec.org/acquisition/open-access" type="application/x-zim" href="https://lb.download.kiwix.org/zim/wikipedia/wikipedia_ja_all_maxi_2026-10.zim.meta4"/></entry>`
	feed := "<feed>" + item + item + "</feed>"
	got, err := kiwixEntries([]byte(feed))
	if err != nil || len(got) != 1 || len(got[0].Meta.Languages) != 1 || got[0].Meta.Languages[0].Language != "ja" || !strings.Contains(got[0].Title, "Metalink") {
		t.Fatal(got, err)
	}
	for _, unsafe := range []string{strings.ReplaceAll(feed, "lb.download.kiwix.org", "evil.example"), strings.ReplaceAll(feed, "open-access", "purchase"), strings.ReplaceAll(feed, "content/wikipedia", "content/other")} {
		if hits, err := kiwixEntries([]byte(unsafe)); err != nil || len(hits) != 0 {
			t.Error(hits, err)
		}
	}
	for _, q := range []string{"Wikipedia", "维基百科", "ウィキペディア", "Википедия"} {
		p := NewPlan(q, "zh", "", "", "")
		p.Sources = []string{"kiwix"}
		first, _ := p.Route(configuredFixtures())
		if len(first) != 1 || len(p.ForEngine("kiwix")) != 1 || p.ForEngine("kiwix")[0].Text != "Wikipedia" {
			t.Fatal(q, p)
		}
	}
	p := NewPlan("unrelated", "en", "", "", "")
	p.Sources = []string{"kiwix"}
	if a, _ := p.Route(configuredFixtures()); len(a) != 0 {
		t.Fatal("unrelated query routed to OPDS")
	}
}
func TestMultilingualAndTermBoundaries(t *testing.T) {
	for _, query := range []string{"apprentissage automatique", "maschinelles lernen", "機械学習", "机器学习", "기계 학습", "машинное обучение", "aprendizaje automático"} {
		p := NewPlan(query, "zh", "", "", "")
		if len(p.Variants) > 4 || !p.MatchesTitle("Machine Learning Handbook") || p.ForEngine("arxiv")[0].Text != "machine learning" {
			t.Errorf("%s -> %+v", query, p)
		}
	}
	for _, tc := range []struct {
		q, title string
		want     bool
	}{
		{"go", "Google projects", false}, {"ai", "Railway timetable", false}, {"rust", "Trust services", false}, {"ai", "Generative AI—from theory", true}, {"game", "Games archive", true}, {"GTA6", "GTa60 samples", false}, {"PS2", "apps2", false}, {"电影", "科幻电影", true}, {`"机器学习"`, "Machine Learning", false},
	} {
		if got := NewPlan(tc.q, "zh", "", "", "").MatchesTitle(tc.title); got != tc.want {
			t.Errorf("%q in %q = %v", tc.q, tc.title, got)
		}
	}
}
