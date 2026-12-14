package web

import (
	"io/fs"
	"regexp"
	"testing"

	"github.com/devin740/LinkRadar/internal/i18n"
	webassets "github.com/devin740/LinkRadar/web"
)

func TestTemplatesParseInEveryLanguage(t *testing.T) {
	s := &Server{}
	if err := s.loadTemplates(); err != nil {
		t.Fatal(err)
	}
	if len(s.pages) != 12 {
		t.Fatalf("languages = %d", len(s.pages))
	}
	for lang, set := range s.pages {
		if set["home"] == nil || set["list"] == nil || set["status"] == nil {
			t.Fatalf("%s: missing pages", lang)
		}
	}
}

// Every literal passed to t/tf in a template must have a translation in every language.
func TestTemplateStringsTranslated(t *testing.T) {
	re := regexp.MustCompile(`[({]\{?(?:t|tf) "((?:[^"\\]|\\.)+)"`)
	names, _ := fs.Glob(webassets.FS, "templates/*.html")
	var src []string
	seen := map[string]bool{}
	for _, n := range names {
		b, _ := webassets.FS.ReadFile(n)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				src = append(src, m[1])
			}
		}
	}
	if len(src) < 100 {
		t.Fatalf("only %d strings found", len(src))
	}
	for _, l := range i18n.Langs {
		if l.Code == i18n.Source {
			continue
		}
		if miss := i18n.Missing(l.Code, src); len(miss) > 0 {
			t.Errorf("%s: %d untranslated, e.g. %q", l.Code, len(miss), miss[:min(5, len(miss))])
		}
	}
}
