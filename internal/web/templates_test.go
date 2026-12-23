package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/metrics"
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

func TestCollectorPanels(t *testing.T) {
	s := &Server{}
	if err := s.loadTemplates(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, panel string }{{"home", "console-mini"}, {"status", "console"}} {
		t.Run(tc.name, func(t *testing.T) {
			p := page{
				Status: &StatusStrip{Level: "critical", Text: "采集已停止"},
				Data:   map[string]any{"Activity": Activity{Sys: SysSummary{MemPct: -1, DiskPct: -1, CPUPct: 0}}},
			}
			render := func() string {
				var buf bytes.Buffer
				if err := s.pages[i18n.Source][tc.name].ExecuteTemplate(&buf, tc.panel, p); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			}
			got := render()
			if !strings.Contains(got, ">采集已停止<") || strings.Contains(got, ">正在工作<") || strings.Contains(got, "-1%") ||
				strings.Count(got, ">—<") != 2 || !strings.Contains(got, ">0%<") {
				t.Errorf("incorrect stopped panel or missing usage metrics: %s", got)
			}
			p.Status = &StatusStrip{Level: "good", Text: "采集运行正常"}
			if !strings.Contains(render(), ">采集运行正常<") {
				t.Error("missing healthy indicator")
			}
		})
	}
}

func TestChartNumberLocale(t *testing.T) {
	for lang, want := range map[string]string{"en": "12K", "zh-CN": "1.2万", "ja": "1.2万", "ko": "1.2만"} {
		tpl := template.Must(template.New("counts").Funcs(langFuncs(lang)).Parse(`{{hourlyChart .Hours true}}{{hbars .Counts 5 ""}}`))
		var buf bytes.Buffer
		err := tpl.Execute(&buf, map[string]any{
			"Hours":  []metrics.HourPoint{{Created: 12000}},
			"Counts": []metrics.NamedCount{{Count: 12000}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(buf.String(), ">"+want+"<") < 2 || !strings.Contains(buf.String(), "class=\"hb-value\">"+want+"<") {
			t.Errorf("%s: chart and list must both use %q", lang, want)
		}
	}
}

func TestStorageNamesFollowInterface(t *testing.T) {
	s := &Server{}
	if err := s.loadTemplates(); err != nil {
		t.Fatal(err)
	}
	d := metrics.Detail{Tables: []metrics.NamedCount{{Key: "classifications", Name: "分类记录", Count: 1}, {Key: "repos", Name: "开源项目", Count: 1}, {Key: "future_table", Name: "future_table", Count: 1}}, DBSize: 3}
	for lang, set := range s.pages {
		var b bytes.Buffer
		if err := set["status"].ExecuteTemplate(&b, "sysdetail", d); err != nil {
			t.Fatal(err)
		}
		got := b.String()
		if !strings.Contains(got, i18n.T(lang, "分类记录")) || strings.Count(got, "future_table") != 1 || !strings.Contains(got, "classifications") {
			t.Errorf("%s: incorrect translated labels or duplicate table names", lang)
		}
	}
}
