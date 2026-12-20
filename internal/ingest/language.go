package ingest

import (
	"regexp"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Aspect is page, title, catalog, resource, audio or subtitle. Language of the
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
