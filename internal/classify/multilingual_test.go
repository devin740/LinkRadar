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
		"Windows_11_Pro_x64.iso": "os-image", "The Apartment D2 (anglais/Macintosh)": "macos",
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

func TestWorkEvidenceAndWebsiteSubject(t *testing.T) {
	e := NewEngine([]Rule{{Category: "game", Kind: "keyword", Pattern: "GTA6", Weight: 1.1}})
	for title, want := range map[string]string{
		"Treasure Island (version 5) · treasureisland 34 stevenson 64kb": "audiobook",
		"GTA6 Grand Theft Auto VI - The Album":                           "music",
		"GTA6 game with soundtrack":                                      "game",
		"GTA6 原声专辑":                                                      "ost",
		"Banda sonora original":                                          "music",
		"Treasure Island · LibriVox":                                     "audiobook",
	} {
		if got := e.Classify(Input{Title: title}); got.Category != want {
			t.Errorf("%q got %s, %v", title, got.Category, got.Scores)
		}
	}
	site := NewSiteEngine([]Rule{{Category: "resource", Kind: "source_hint", Pattern: "has_resource_links", Weight: .9}}, map[string]string{"tech-oss": "tech", "read-ebook": "reading"})
	for name, want := range map[string]string{"Get openSUSE": "tech-oss", "F-Droid – Free and Open Source Android App Repository": "tech-oss", "Free Audiobooks": "read-ebook", "Royalty-Free Music": "music", "University of Tokyo": "education", "Bibliothèque nationale de France": "reading"} {
		if got := site.Classify(Input{Title: name, SourceHints: []string{"has_resource_links"}}); got.Category != want {
			t.Errorf("%s got %s %v", name, got.Category, got.Scores)
		}
	}
}

func TestWebsiteDirectoriesAndDefaults(t *testing.T) {
	site := NewSiteEngine(nil, nil)
	for name, want := range map[string]string{
		"AI Tools Directory":                             "ai",
		"The Best SaaS Directory for Builders":           "portal",
		"Portale Opendata":                               "portal",
		"Open Data - Comune di Piacenza":                 "gov",
		"京都国立博物館オンラインショップ":                               "shopping",
		"Read the Docs":                                  "tech-dev",
		"Explore - Find your favorite videos on TikTok":  "video-online",
		"WARNING PAGE - THIS WEBSITE IS FOR ADULTS ONLY": "adult",
		"IIS Windows Server":                             Uncategorized,
		"Adult education and literacy":                   "education",
	} {
		if got := site.Classify(Input{Title: name}); got.Category != want {
			t.Errorf("%s: %s want %s (%v)", name, got.Category, want, got.Scores)
		}
	}
}

func TestInternationalSiteEvidence(t *testing.T) {
	e := NewSiteEngine(nil, nil)
	for title, want := range map[string]string{"DSpace Repository": "research", "Open Data - Helsinki": "research", "Example 株式会社": "company", "厦门环保科技有限公司": "company", "Museo del Prado": "culture", "서울대학교": "education", "Public Health Services": "health", "Documentation – x": "tech-dev", "My homepage": Uncategorized} {
		if got := e.Classify(Input{Title: title}); got.Category != want {
			t.Errorf("%s => %s (%v)", title, got.Category, got.Scores)
		}
	}
}

func TestPayloadOverridesUnrelatedPlatformCopy(t *testing.T) {
	e := NewEngine([]Rule{
		{Kind: "keyword", Pattern: "macos", Category: "macos", Weight: .4},
		{Kind: "keyword", Pattern: "windows", Category: "windows", Weight: .5},
		{Kind: "keyword", Pattern: "steam", Category: "pcgame", Weight: .5},
	})
	for title, want := range map[string]string{
		"The Ultimate Ubuntu Handbook - A complete guide to Ubuntu 24.04 [PDF]": "techbook",
		"Blender 5.3 Reference Manual¶":                                         "document", "Blender 5.3 Python API Documentation": "document",
		"Linux mint 22 Cinnamon 64bit ISO": "os-image", "Fedora Workstation 42 live ISO": "os-image", "图形设计工具使用手册.pdf": "document",
	} {
		got := e.Classify(Input{Title: title, Description: "Download for Windows, Steam and macOS"})
		if got.Category != want {
			t.Errorf("%s = %s %v", title, got.Category, got.Scores)
		}
	}
}

func TestCatalogAndLanguageBoundaries(t *testing.T) {
	e := NewEngine(nil)
	yes := []string{"ＳＳＩＳ－１２３", "[SSNI_0123].1080p.mkv", "IPZZ123", "FC2-PPV-1234567", "fc2ppv123456.mp4", "MIＤV-123-C.torrent", "sone–123", "ABP-123", "STARS-456", "IPX-345.4k.mkv", "film per adulti", "films pour adultes", "película para adultos", "filmes para adultos", "фильмы для взрослых", "성인 영화", "หนังผู้ใหญ่"}
	no := []string{"1234567", "ISO-9001", "IPX-67", "ISO-123", "ABC-123", "SSIS 2022", "SSIS-123.pdf", "SSIS-123 setup.exe", "SQL Server SSIS 123 tutorial", "Adult education", "成人教育", "educación para adultos", "https://example.org/ipx-123", "SSIS-123.md", "IPX-1234", "FC2-123456", "RFC-123", "S01E03", "星空 1080p", "影片 2024", "SSD-256", "sensor MIDV-123"}
	for want, names := range map[bool][]string{true: yes, false: no} {
		for _, name := range names {
			r := e.Classify(Input{Title: name})
			if r.Adult != want || e.ReferenceAdult(name, "") != want {
				t.Errorf("age %q: %#v", name, r)
			}
		}
	}
	if !e.Classify(Input{Title: "Folder", Files: []File{{Path: "folder/IPZZ-123.mp4", Size: 10000000}}}).Adult || NewSiteEngine(nil, nil).Classify(Input{Title: "IPZZ-123"}).Adult {
		t.Fatal("resource filename and site boundaries")
	}
	t.Logf("explicit=%d controls=%d", len(yes), len(no))
}

func TestAdditionalLanguages(t *testing.T) {
	e := NewEngine(nil)
	cases := map[string]string{
		"取扱説明書": "document", "คู่มือการใช้งาน": "document", "使用手冊": "document", "사용자 설명서": "document", "Benutzerhandbuch": "document", "MANUAL DO USUÁRIO": "document", "Руководство пользователя": "document", "manuel utilisateur": "document", "manuale utente": "document", "manual de usuario": "document", "دليل المستخدم": "document", "panduan pengguna": "document",
		"บทความวิจัย": "paper", "學術論文": "paper", "学术论文": "paper", "学術論文": "paper", "학술 논문": "paper", "Artículo científico": "paper", "научная статья": "paper", "bài báo khoa học": "paper", "Article scientifique": "paper", "Artigo científico": "paper",
		"線上課程": "course", "原始碼": "sourcecode", "ซอร์สโค้ด": "sourcecode", "資料集下載": "dataset", "เกมพีซี": "pcgame", "專輯下載": "music", "kostenlose Software": "software", "audiolibro italiano": "audiobook",
	}
	for title, want := range cases {
		if r := e.Classify(Input{Title: title}); r.Category != want {
			t.Errorf("%s => %s want %s %v", title, r.Category, want, r.Scores)
		}
	}
	t.Logf("labelled=%d", len(cases))
}
