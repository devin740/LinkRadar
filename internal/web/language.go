package web

import (
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/ingest"
)

func validLanguage(l string) bool  { return search.ValidLanguage(l) }
func validTarget(c, p string) bool { return search.ValidTarget(c, p) }

func (v *ResourceView) LanguageInfo() ingest.LanguageInfo {
	return v.Meta.LanguageInfo(v.Title, v.Description, nil)
}

func (v *ResourceView) hiddenFromPublic(hideAdult bool) bool {
	return hideAdult && v.Category == "adult" || v.contentRating.Hidden(hideAdult) || v.Meta.ContentRating(v.Title).Hidden(hideAdult)
}
