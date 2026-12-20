package classify

import "testing"

// Independent site titles, including two pages with no subject evidence.
func TestMultilingualWebsiteSample(t *testing.T) {
	e := NewSiteEngine(nil, nil)
	sample := map[string]string{
		"Orion · Guia e manual do usuário":          "tech-dev",
		"Nord · Benutzerhandbuch für Entwickler":    "tech-dev",
		"Σειρά Atlas | panduan pengguna":            "tech-dev",
		"Aster 学術論文アーカイブ":                           "research",
		"星空學術論文索引":                                  "research",
		"Neva — научная статья о климате":           "research",
		"Orion | Article scientifique · Astronomie": "research",
		"Terra บทความวิจัย":                         "research",
		"Aster · Artigo científico sobre aves":      "research",
		"Atlas 사용자 설명서":                             "tech-dev",
		"Orient 線上課程":                               "edu-course",
		"Ciel · Cours en ligne":                     "edu-course",
		"Tierra | Juegos para PC":                   "game-download",
		"Cobalt · フリーソフト":                           "res-soft",
		"Orion ซอร์สโค้ด":                           "tech-oss",
		"Atlas · código fuente":                     "tech-oss",
		"Blue Moon · 電子書籍":                          "read-ebook",
		"Atlas | buku audio":                        "read-ebook",
		"Orion":                                     Uncategorized, "Index": Uncategorized,
	}
	var correct, unknown int
	for title, want := range sample {
		r := e.Classify(Input{Title: title})
		if r.Category == Uncategorized {
			unknown++
		}
		if r.Category == want {
			correct++
		} else {
			t.Log(title, want, r.Category)
		}
	}
	t.Logf("sites correct=%d/%d unknown=%d/%d", correct, len(sample), unknown, len(sample))
	if correct < 18 || unknown < 2 {
		t.Error("review site evidence and false positives")
	}
}
