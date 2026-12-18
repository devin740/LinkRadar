// Package i18n translates the visitor-facing interface into 12 languages. Source strings are
// the Chinese (zh-CN) texts used in templates and code; each locale file maps a source string
// to its translation. A missing translation falls back to English, then to the source.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

// Lang is a supported interface language.
type Lang struct {
	Code string // BCP 47
	Name string // in its own language
}

// Langs are the supported languages, in menu order. zh-CN is the source language.
var Langs = []Lang{
	{"en", "English"}, {"zh-CN", "简体中文"}, {"zh-TW", "繁體中文"}, {"ja", "日本語"}, {"ko", "한국어"}, {"de", "Deutsch"},
	{"fr", "Français"}, {"es", "Español"}, {"ru", "Русский"}, {"pt-BR", "Português (Brasil)"}, {"it", "Italiano"}, {"th", "ไทย"},
}

const Source = "zh-CN"
const Default = "en"

//go:embed locales/*.json
var files embed.FS

var catalogs = map[string]map[string]string{}

func init() {
	names, _ := fs.Glob(files, "locales/*.json")
	for _, n := range names {
		b, err := files.ReadFile(n)
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(fmt.Sprintf("i18n %s: %v", n, err))
		}
		catalogs[strings.TrimSuffix(strings.TrimPrefix(n, "locales/"), ".json")] = m
	}
}

// Valid reports whether code is a supported language.
func Valid(code string) bool {
	for _, l := range Langs {
		if l.Code == code {
			return true
		}
	}
	return false
}

// T translates s into lang.
func T(lang, s string) string {
	if lang == Source || s == "" {
		return s
	}
	if v, ok := catalogs[lang][s]; ok && v != "" {
		return v
	}
	if v, ok := catalogs["en"][s]; ok && v != "" {
		return v
	}
	return s
}

// Tf translates a format string, then formats it.
func Tf(lang, format string, a ...any) string { return fmt.Sprintf(T(lang, format), a...) }

// Missing lists source strings without a translation in lang (for completeness checks).
func Missing(lang string, sources []string) []string {
	var out []string
	for _, s := range sources {
		if _, ok := catalogs[lang][s]; !ok {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// Match picks the best supported language for an Accept-Language header ("" if none).
func Match(accept string) string {
	type cand struct {
		tag string
		q   float64
	}
	var cs []cand
	for _, part := range strings.Split(accept, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			q, _ = strconv.ParseFloat(v, 64)
		}
		tag = strings.TrimSpace(tag)
		if tag != "" && q > 0 && q <= 1 {
			cs = append(cs, cand{strings.ToLower(tag), q})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].q > cs[j].q })
	for _, c := range cs {
		if l := normalize(c.tag); l != "" {
			return l
		}
	}
	return ""
}

func normalize(tag string) string {
	switch {
	case tag == "zh-tw" || tag == "zh-hk" || tag == "zh-mo" || strings.HasPrefix(tag, "zh-hant"):
		return "zh-TW"
	case tag == "zh" || strings.HasPrefix(tag, "zh-"):
		return "zh-CN"
	case tag == "pt" || strings.HasPrefix(tag, "pt-"):
		return "pt-BR"
	}
	base, _, _ := strings.Cut(tag, "-")
	for _, l := range Langs {
		if strings.ToLower(l.Code) == base {
			return l.Code
		}
	}
	return ""
}
