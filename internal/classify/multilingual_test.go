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

func TestEditionAndDocumentContext(t *testing.T) {
	e := NewEngine(nil)
	for title, want := range map[string]string{
		"VBoxGuestAdditions_7.2.0_RC1.iso": "software", "Movie.iso": "uncategorized",
		"Windows_11_Pro_x64.iso": "windows", "The Apartment D2 (anglais/Macintosh)": "macos",
		"高跟鞋 하이힐 (2014) 电影 夸克网盘资源": "movie", "星の旅 第２３話": "tv", "Вечер 2 сезон": "tv",
		"漫画 第12話.cbz": "comic", "Capítulo 12.epub": "book", "웹툰 2화.cbz": "comic",
		"学位論文 海の研究": "paper", "환경 박사논문": "paper", "Tesis doctoral en física": "paper",
		"Правила землепользования и застройки города": "document",
		"Données statistiques 2026.csv.gz":            "dataset",
	} {
		if got := e.Classify(Input{Title: title}); got.Category != want {
			t.Errorf("%q => %s want %s %v", title, got.Category, want, got.Scores)
		}
	}
	profile := VerifiedFiles([]File{{Path: "novel.epub", Size: 100}})
	if got := e.Classify(Input{Title: "bundle.zip", Profile: profile}); got.Category != "book" {
		t.Errorf("ignored verified profile: %+v", got)
	}
}
