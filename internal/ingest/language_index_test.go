package ingest

import (
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestCourseTitleLanguage(t *testing.T) {
	for _, title := range []string{"Macroeconomic Theory I", "Statistical Methods in Economics", "Financial Markets", "Environmental Policy and Economics"} {
		codes := languageCodes("MIT OpenCourseWare · "+title, Meta{UpstreamType: "release:course"})
		if len(codes) != 1 || codes[0] != "en" {
			t.Fatal(title, codes)
		}
	}
}

func TestResourceLanguageSignals(t *testing.T) {
	for _, tc := range [][2]string{
		{"Original.Audio_English.DDP5.1.mkv", "en"}, {"Original JPN TrueHD7.1 [sub:fr]", "ja"}, {"Audio:Russian [sub:zh]", "ru"},
		{"The.Return.1080p.English.Subs", ""}, {"The.Story.of.My.Life.epub", "en"}, {"Source code", ""},
		{".epub", ""}, {"Python 3.12 x64", ""}, {"Ubuntu [sub:zh]", ""},
		{"The Art of Programming.epub", "en"}, {"Guide pratique du jardinage", "fr"},
		{"Introducción a la programación", "es"}, {"Einführung in die Physik", "de"},
		{"Guida alla programmazione", "it"}, {"Introdução à programação", "pt"},
		{"中文入门指南 [language:pt-BR]", "pt"}, {"日本語の本", "ja"}, {"한국어 입문서", "ko"},
		{"编程基础电子书", "zh"}, {"История России", "ru"}, {"ภาษาไทยเบื้องต้น", "th"},
		{"古典名著", "zh"}, {"四大名著", "zh"}, {"解密", "zh"}, {"文学散文", "zh"}, {"霍达文集", "zh"},
		{"诗词第18组", "zh"}, {"qianer 学诗词242.txt", "zh"}, {"简历模板", "zh"},
		{"Episode.S01E09.JPN.AAC.mkv", "ja"}, {"wikipedia_ja_all_maxi.zim", "ja"},
		{"frwiktionary-latest-pages-articles.xml.bz2", "fr"}, {"東京", ""}, {"Movie [audio:ko] [audio:ja] [sub:en]", "ja,ko"},
		{"Linux 英文原版", "en"}, {"Wireshark Developer's Guide", "en"},
	} {
		m := Meta{PageLanguage: "fr"}
		m.languageHints(tc[0])
		if got := strings.Join(languageCodes(tc[0], m), ","); got != tc[1] {
			t.Errorf("%q: got %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestIndexLanguagesBackfill(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, `INSERT INTO resources(title,meta) SELECT '课程教程','{"languages":[{"aspect":"resource","language":"fr"}]}'::jsonb FROM generate_series(1,1501)`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1501, 0} {
		if got, err := IndexLanguages(ctx, pool); err != nil || got != want {
			t.Fatalf("got %d want %d: %v", got, want, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM resource_languages WHERE codes=ARRAY['fr']`).Scan(&n); err != nil || n != 1501 {
		t.Fatalf("resource evidence: %d %v", n, err)
	}
}

func TestUpgradeOnlyUnknownLanguages(t *testing.T) {
	ctx, pool := t.Context(), testdb.New(t)
	if _, err := pool.Exec(ctx, `WITH inserted AS (INSERT INTO resources(title) VALUES ('古典名著'),('解密') RETURNING id,title)
 INSERT INTO resource_languages(resource_id,codes,revision) SELECT id,CASE WHEN title='解密' THEN ARRAY['fr'] ELSE '{}'::text[] END,1 FROM inserted`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1, 0} {
		if got, err := IndexLanguages(ctx, pool); err != nil || got != want {
			t.Fatalf("updated %d, want %d, err %v", got, want, err)
		}
	}
	var got string
	if err := pool.QueryRow(ctx, `SELECT string_agg(codes[1],',' ORDER BY resource_id) FROM resource_languages`).Scan(&got); err != nil || got != "zh,fr" {
		t.Fatal(got, err)
	}
}

func TestAudioLanguageFromVerifiedFileOnly(t *testing.T) {
	m := Meta{Upstream: "native-dht", Files: []classify.File{
		{Path: "RUS.AAC/test.mkv", Size: 18}, {Path: "test.GER.AAC.srt", Size: 100}, {Path: "test.FRA.AAC.mp4"}, {Path: "x/test_ENG_AC3.mp4", Size: 100},
	}}
	if got := strings.Join(languageCodes("DVD", m), ","); got != "en" {
		t.Fatal(got)
	}
	m.Upstream = ""
	if got := languageCodes("DVD", m); len(got) > 0 {
		t.Fatal(got)
	}
}

func TestProjectAndPayloadLanguages(t *testing.T) {
	for title, want := range map[string]string{
		"itwikisource-20261201-page.sql.gz":                              "",
		"itwikisource-20261201-siteinfo-namespaces.json.gz":              "",
		"itwikisource-20261201-stub-articles.xml.gz":                     "",
		"itwikisource-latest-all-titles-in-ns0.gz":                       "",
		"itwikisource-20261201-pages-articles-multistream-index.txt.bz2": "",
		"jawiki-20261201-pages-articles1.xml-p1p15000.bz2":               "ja",
		"itwikisource-20261201-pages-meta-history.xml.7z":                "it",
		"frwiktionary-latest-pages-articles.xml.bz2":                     "fr",
	} {
		m := Meta{TitleLanguage: "en", Languages: []LanguageEvidence{{Aspect: "resource", Language: "it", Source: "publisher_filename"}}}
		if got := strings.Join(languageCodes(title, m), ","); got != want {
			t.Errorf("%s got %q, want %q", title, got, want)
		}
	}
}

func TestUpgradeOldDumpLanguage(t *testing.T) {
	ctx, pool := t.Context(), testdb.New(t)
	if _, err := pool.Exec(ctx, `WITH inserted AS (INSERT INTO resources(title) VALUES ('itwikisource-20261201-externallinks.sql.gz'),('Guida alla musica') RETURNING id)
	INSERT INTO resource_languages(resource_id,codes,revision) SELECT id,ARRAY['it'],3 FROM inserted`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1, 0} {
		if n, err := IndexLanguages(ctx, pool); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM resource_languages WHERE (revision=4 AND cardinality(codes)=0) OR (revision=3 AND codes=ARRAY['it'])`).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestCatalogEditionEvidence(t *testing.T) {
	for title, want := range map[string]string{
		"Example (japonais/Macintosh)": "ja", "Example (anglais/Macintosh)": "en", "An example (coréen/Windows)": "ko",
		"Romaji [English] [Digital].cbz": "en", "Film [English] [sub:fr] WEB-DL.mkv": "",
		"Another long collection [Digital].zip": "", "Film [audio:ja] [English] WEB-DL.mkv": "ja",
		"Українська історія": "uk", "Беларуская мова ў школе": "be",
	} {
		if got := strings.Join(languageCodes(title, Meta{TitleLanguage: "ht"}), ","); got != want {
			t.Errorf("%s => %s want %s", title, got, want)
		}
	}
}

func TestScholarlyTitleHints(t *testing.T) {
	for title, want := range map[string]string{
		"Statistical Methods": "en", "Thèse de doctorat": "fr", "Daten und Statistik": "de",
		"Tesis de investigación": "es", "Metodi di ricerca": "it", "Pesquisa e dados": "pt",
		"Physics physics": "", "Datos y dados": "", "Statistical Methods / Données statistiques": "",
	} {
		if got := ShortTitleLanguage(title); got != want {
			t.Errorf("%q: %q want %q", title, got, want)
		}
	}
}
