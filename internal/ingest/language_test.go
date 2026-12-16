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
