package ingest

import (
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestResourceLanguageSignals(t *testing.T) {
	for _, tc := range [][2]string{
		{".epub", ""}, {"Python 3.12 x64", ""}, {"Ubuntu [sub:zh]", ""},
		{"The Art of Programming.epub", "en"}, {"Guide pratique du jardinage", "fr"},
		{"Introducción a la programación", "es"}, {"Einführung in die Physik", "de"},
		{"Guida alla programmazione", "it"}, {"Introdução à programação", "pt"},
		{"中文入门指南 [language:pt-BR]", "pt"}, {"日本語の本", "ja"}, {"한국어 입문서", "ko"},
		{"编程基础电子书", "zh"}, {"История России", "ru"}, {"ภาษาไทยเบื้องต้น", "th"},
		{"東京", ""}, {"Movie [audio:ko] [audio:ja] [sub:en]", "ja,ko"},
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
