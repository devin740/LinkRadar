package ingest

import (
	"regexp"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Aspect is page, title, catalog, journal, resource, audio or subtitle. Language of the
// container/description must never become a claim about its contents.
type LanguageEvidence struct {
	Aspect     string `json:"aspect"`
	Language   string `json:"language"`
	Source     string `json:"source"`
	Confidence int    `json:"confidence"`
}

var languageTag = regexp.MustCompile(`(?i)\[(audio|sub|subtitle|language):\s*([a-z]{2}(?:-[a-z]{2})?)\]`)

func (m *Meta) languageHints(title string) {
	if m.PageLanguage != "" {
		m.Languages = addLanguage(m.Languages, LanguageEvidence{"page", m.PageLanguage, "page_metadata", 70})
	}
	m.TitleLanguage = textsearch.ProseLanguage(title)
	if m.TitleLanguage != "" {
		m.Languages = addLanguage(m.Languages, LanguageEvidence{"title", m.TitleLanguage, "detector", 75})
	}
	for _, v := range languageTag.FindAllStringSubmatch(title, 12) {
		aspect := strings.ToLower(v[1])
		switch aspect {
		case "sub":
			aspect = "subtitle"
		case "language":
			aspect = "resource"
		}
		m.Languages = addLanguage(m.Languages, LanguageEvidence{aspect, strings.ToLower(v[2]), "title_tag", 65})
	}
}
func addLanguage(list []LanguageEvidence, e LanguageEvidence) []LanguageEvidence {
	if len(list) < 32 && !slices.Contains(list, e) {
		return append(list, e)
	}
	return list
}

// LanguageInfo separates article metadata, source-page locale and estimates.
// A catalogue language is never proof of a file's contents.
type LanguageInfo struct {
	Title, Page                                  string
	Document, Journal, Audio, Subtitle, Inferred []string
}

func languageCode(raw string) string {
	code, _, _ := strings.Cut(strings.ToLower(raw), "-")
	if len(code) == 2 && code[0] >= 'a' && code[0] <= 'z' && code[1] >= 'a' && code[1] <= 'z' {
		return code
	}
	return ""
}

func (m Meta) LanguageInfo(title, description string, codes []string) LanguageInfo {
	v := LanguageInfo{Page: languageCode(m.PageLanguage)}
	if t := titleCodes(languageTag.ReplaceAllString(title, " "), m.TitleLanguage); len(t) == 1 {
		v.Title = t[0]
	}
	add := func(dst *[]string, code string) {
		if code = languageCode(code); code != "" && !slices.Contains(*dst, code) {
			*dst = append(*dst, code)
		}
	}
	for _, e := range m.Languages {
		switch e.Aspect {
		case "page":
			if v.Page == "" {
				v.Page = languageCode(e.Language)
			}
		case "audio":
			add(&v.Audio, e.Language)
		case "subtitle":
			add(&v.Subtitle, e.Language)
		case "journal":
			add(&v.Journal, e.Language)
		case "resource":
			switch {
			case e.Source == "journal_language" || e.Source == "publisher_catalogue" && strings.HasPrefix(description, "DOAJ · "):
				// Older imports used the general catalogue label for DOAJ.
				add(&v.Journal, e.Language)
			case e.Source == "publisher_catalogue" || e.Source == "opds_language" || e.Source == "distribution_language":
				add(&v.Document, e.Language)
			default:
				add(&v.Inferred, e.Language)
			}
		}
	}
	if codes == nil {
		codes = languageCodes(title, m)
	}
	for _, code := range codes {
		if !slices.Contains(v.Document, code) && !slices.Contains(v.Journal, code) && !slices.Contains(v.Audio, code) && code != v.Title {
			add(&v.Inferred, code)
		}
	}
	return v
}
