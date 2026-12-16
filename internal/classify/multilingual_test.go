package classify

import "testing"

func TestInternationalTitles(t *testing.T) {
	e := NewEngine(nil)
	for s, want := range map[string]string{
		"Curso de fotografía": "course", "Урок 12. История.mp4": "course", "Livre numérique": "book", "الموسيقى - كتاب صوتي": "audiobook",
		"Роман Аудиокнига": "audiobook", "Documentário da natureza": "documentary", "第23話 星座": "tv", "الحلقة ٣": "tv",
		"공공데이터 목록": "dataset", "Données ouvertes": "dataset", "オンライン講座": "course", "पाठ ३": "course",
		"NOTemporada 15": "uncategorized", "Juegos para PC": "pcgame",
	} {
		if r := e.Classify(Input{Title: s}); r.Category != want {
			t.Errorf("%s => %s want %s (%v)", s, r.Category, want, r.Scores)
		}
	}
	if r := NewSiteEngine(nil, nil).Classify(Input{Title: "Portail de données ouvertes"}); r.Category != "resource" {
		t.Error(r)
	}
}

func TestAdditionalScripts(t *testing.T) {
	e := NewEngine(nil)
	for title, want := range map[string]string{
		"Lekcja_13 Polski": "course", "Odcinek.23.mkv": "tv", "Oppitunti 9": "course", "Βουνά ντοκιμαντέρ": "documentary", "Series.Επεισόδιο.07": "tv", "பாடம் ௩": "course", "কথা অডিওবুক": "audiobook", "Książka elektroniczna": "book", "Åpne data Norge": "dataset", "Kod źródłowy": "sourcecode", "उदाहरण सोर्स कोड": "sourcecode", "SomeOdcinek23": "uncategorized",
	} {
		if got := e.Classify(Input{Title: title}); got.Category != want {
			t.Errorf("%s: %s want %s", title, got.Category, want)
		}
	}
}
