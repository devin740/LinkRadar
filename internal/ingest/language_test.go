package ingest

import "testing"

func TestSeparateLanguages(t *testing.T) {
	m := Meta{PageLanguage: "ja"}
	m.languageHints("Ubuntu [audio:ko] [sub:en] [sub:zh]")
	if len(m.Languages) != 4 || m.TitleLanguage != "" {
		t.Fatal(m)
	}
	n := Meta{PageLanguage: "fr"}
	n.languageHints("Ubuntu [sub:en]")
	for _, auth := range []bool{true, false} {
		out := mergeMeta(m, n, auth)
		if len(out.Languages) != 5 {
			t.Fatal(out)
		}
		for _, e := range out.Languages {
			if e.Aspect == "resource" || e.Source == "" || e.Confidence < 1 {
				t.Fatal(e)
			}
		}
	}
}

func TestOPDSRefresh(t *testing.T) {
	old := Meta{Languages: []LanguageEvidence{{"resource", "en", "opds_language", 95}, {"resource", "fr", "opds_language", 95}}}
	incoming := Meta{Languages: []LanguageEvidence{{"catalog", "mul", "opds_language", 95}}}
	for _, auth := range []bool{true, false} {
		m := mergeMeta(old, incoming, auth)
		if got := languageCodes("The Art of Design [Kiwix Metalink]", m); len(got) > 0 {
			t.Fatal(got)
		}
		m.Languages = append(m.Languages, LanguageEvidence{"audio", "de", "track", 98})
		if got := languageCodes("The Art of Design [Kiwix Metalink]", m); len(got) != 1 || got[0] != "de" {
			t.Fatal(got)
		}
	}
}
