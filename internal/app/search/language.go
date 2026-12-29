package search

import (
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

func ValidLanguage(l string) bool {
	switch l {
	case "", "en", "zh", "ja", "ko", "de", "es", "it", "fr", "pt", "ru", "th":
		return true
	}
	return false
}
func ValidTarget(category, platform string) bool {
	if platform != "" && linkid.ProviderNames[platform] == "" {
		return false
	}
	switch category {
	case "", "software", "video", "movie", "anime", "book", "music", "game", "dataset", "course", "code", "document", "cloud":
		return true
	}
	return false
}

// Language affects ordering only. Page language is a weak tie breaker:
// an English download page can carry Japanese files and vice versa.
func languageOrder(query, locale string, arg func(any) string) string {
	if locale == "" {
		return ""
	}
	lang := textsearch.PreferredLanguage(query, locale)
	if lang == "" {
		return ""
	}
	// Use the title script even for older records without page metadata.
	const han = `r.title COLLATE "C" ~ '[一-鿿㐀-䶿]'`
	const kana = `r.title COLLATE "C" ~ '[ぁ-ヿ]'`
	const other = `r.title COLLATE "C" ~ '[ぁ-ヿ一-鿿㐀-䶿가-힣Ѐ-ӿก-๛א-תء-يऀ-ॿঅ-৿Α-ω]'`
	var script string
	switch lang {
	case "zh":
		script = "WHEN " + han + " AND NOT " + kana + " THEN 3 WHEN " + han + " THEN 2"
	case "ja":
		script = "WHEN " + kana + " THEN 3 WHEN " + han + " THEN 2"
	case "ko":
		script = `WHEN r.title COLLATE "C" ~ '[가-힣]' THEN 3`
	case "ru":
		script = `WHEN r.title COLLATE "C" ~ '[А-Яа-яЁё]' THEN 3`
	case "th":
		script = `WHEN r.title COLLATE "C" ~ '[ก-๛]' THEN 3`
	default:
		script = "WHEN NOT " + other + ` AND r.title COLLATE "C" ~ '[A-Za-zÀ-ÖØ-öø-ÿ]' THEN 3`
	}
	param := arg(lang)
	return "coalesce((SELECT rl.codes @> ARRAY[" + param + "::text] FROM resource_languages rl WHERE rl.resource_id=r.id), false) DESC, " +
		"coalesce(r.meta->'languages' @> jsonb_build_array(jsonb_build_object('aspect','resource','language'," + param + "::text)),false) DESC, " +
		"coalesce(r.meta->'languages' @> jsonb_build_array(jsonb_build_object('aspect','audio','language'," + param + "::text)),false) DESC, " +
		"coalesce(r.meta->'languages' @> jsonb_build_array(jsonb_build_object('aspect','subtitle','language'," + param + "::text)),false) DESC, " +
		"coalesce(r.meta->>'title_language'=" + param + ",false) DESC, " +
		"CASE " + script + " WHEN NOT " + other + " THEN 1 ELSE 0 END DESC, " +
		"coalesce(r.meta->>'text_language'=" + param + ",false) DESC, " +
		"coalesce(split_part(lower(r.meta->>'page_language'),'-',1)=" + param + ",false) DESC, "
}

// A displayed title is different evidence from a publisher's declared
// article language. Do not promote Japanese titles solely for containing Han.
func titleLanguageOrder(lang string, arg func(any) string) string {
	switch textsearch.PreferredLanguage("", lang) {
	case "zh":
		return `(r.title COLLATE "C" ~ '[一-鿿㐀-䶿]' AND r.title COLLATE "C" !~ '[ぁ-ヿ가-힣]') DESC, `
	case "ja":
		return `(r.title COLLATE "C" ~ '[ぁ-ヿ]') DESC, `
	case "ko":
		return `(r.title COLLATE "C" ~ '[가-힣]') DESC, `
	default:
		return "coalesce(r.meta->>'title_language'=" + arg(textsearch.PreferredLanguage("", lang)) + ",false) DESC, "
	}
}
