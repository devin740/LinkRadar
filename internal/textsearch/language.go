package textsearch

import (
	"strings"
	"unicode"

	"github.com/abadojack/whatlanggo"
)

// PreferredLanguage is a display/request hint, never a content filter. A short
// Latin query like "Python" does not identify a language within the Latin script.
func PreferredLanguage(query, locale string) string {
	base, _, _ := strings.Cut(strings.ToLower(locale), "-")
	var han, latin bool
	for _, r := range query {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			return "ja"
		case unicode.Is(unicode.Hangul, r):
			return "ko"
		case unicode.Is(unicode.Thai, r):
			return "th"
		case unicode.Is(unicode.Cyrillic, r):
			return "ru"
		case unicode.Is(unicode.Han, r):
			han = true
		case unicode.Is(unicode.Latin, r):
			latin = true
		}
	}
	if han {
		if base == "ja" || (len([]rune(query)) <= 4 && !strings.Contains(query, "中文") && !strings.Contains(query, "教程") && !strings.Contains(query, "电影")) {
			return base
		}
		return "zh"
	}
	switch base {
	case "en", "fr", "de", "es", "pt", "it":
		return base
	case "zh", "ja", "ko", "th", "ru":
		// A lone product or project name is often identical across languages.
		if !latin || len(strings.Fields(query)) == 1 {
			return base
		}
	}
	if latin {
		return "en"
	}
	return ""
}

// ProseLanguage is for bounded samples of visible text. Leave short or
// uncertain text untagged, especially product names and release codes.
func ProseLanguage(sample string) string {
	letters := 0
	for _, r := range sample {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters >= 48 {
		info := whatlanggo.Detect(sample)
		if info.IsReliable() {
			return info.Lang.Iso6391()
		}
	}
	return ""
}
