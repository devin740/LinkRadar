package crawler

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/devin740/LinkRadar/internal/linkid"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// A schema.org language may be a BCP 47 tag, a Language object, or
// a list of names. Do not guess from the domain or translated page.
var languageNames = func() map[string]string {
	names := map[string]string{}
	english := display.Languages(language.English)
	for _, b := range language.Supported.BaseLanguages() {
		if len(b.String()) == 2 && b.String() != "zz" {
			if name := english.Name(b); name != "" && name != "Unknown language" {
				names[strings.ToLower(name)] = b.String()
			}
		}
	}
	delete(names, "")
	return names
}()

func stringsOf(v any) []string {
	var out []string
	values, ok := v.([]any)
	if !ok {
		values = []any{v}
	}
	for _, raw := range values[:min(16, len(values))] {
		if s, ok := raw.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func declaredLanguages(v any) []string {
	var codes []string
	values, ok := v.([]any)
	if !ok {
		values = []any{v}
	}
	for _, raw := range values[:min(16, len(values))] {
		if obj, ok := raw.(map[string]any); ok {
			raw = obj["alternateName"]
			if raw == nil {
				raw = obj["name"]
			}
		}
		s, _ := raw.(string)
		s = strings.TrimSpace(s)
		if s == "" || len(s) > 64 {
			continue
		}
		code := languageNames[strings.ToLower(s)]
		if code == "" {
			tag, err := language.Parse(s)
			if err != nil {
				continue
			}
			b, _, _ := tag.Raw()
			code = b.String()
		}
		if len(code) == 2 && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

var digitalBookPage = regexp.MustCompile(`^/(?:[a-z]{2}/)?(audiobook|ebook)/([0-9a-f]{32})(?:/|$)`)
var archiveBook = regexp.MustCompile(`^/details/([a-zA-Z0-9_.-]{1,180})/?$`)
var digitalEpub = regexp.MustCompile(`^/pg/([0-9]{1,10})/pg([0-9]{1,10})(?:-images)?\.epub$`)

// The work declaration and the HTML attachments are separate on DigitalBook.
// Match the work ID across translated editions, then bind only tracks of
// the referenced Archive item. Other recommendations must not inherit it.
func bindWork(base *url.URL, work map[string]any, codes []string, found []linkid.Found) {
	if len(codes) == 0 || base.Host != "www.digitalbook.io" || base.Scheme != "https" {
		return
	}
	page := digitalBookPage.FindStringSubmatch(base.Path)
	if page == nil {
		return
	}
	raw, _ := work["url"].(string)
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != "https" || u.Host != base.Host {
		return
	}
	declared := digitalBookPage.FindStringSubmatch(u.Path)
	if declared == nil || declared[1] != page[1] || declared[2] != page[2] {
		return
	}
	types := stringsOf(work["@type"])
	audio := page[1] == "audiobook"
	if audio && !slices.Contains(types, "Audiobook") || !audio && !slices.Contains(types, "Book") {
		return
	}
	title, _ := work["name"].(string)
	title = cut(squash(title), 140)
	if title == "" {
		return
	}
	var prefix string
	if audio {
		for _, link := range stringsOf(work["sameAs"]) {
			ref, err := url.Parse(link)
			if err != nil || ref.Host != "archive.org" || ref.Scheme != "https" || ref.User != nil {
				continue
			}
			id := archiveBook.FindStringSubmatch(ref.Path)
			if id != nil && id[1] != "." && id[1] != ".." {
				prefix = "/download/" + id[1] + "/"
				break
			}
		}
		if prefix == "" {
			return
		}
	}
	// A single book may have several mirrors, but never label unrelated titles.
	var epubID string
	if !audio {
		for _, f := range found {
			if m := digitalEpub.FindStringSubmatch(strings.TrimPrefix(f.Link.Canonical, "https://www.digitalbook.io")); m != nil && m[1] == m[2] {
				if epubID != "" && epubID != m[1] {
					return
				}
				epubID = m[1]
			}
		}
		if epubID == "" {
			return
		}
	}
	for i := range found {
		f := &found[i]
		if f.Link.Provider != linkid.Direct || len(f.ResourceLanguages) > 0 {
			continue
		}
		file, err := url.Parse(f.Link.Canonical)
		if err != nil || file.User != nil || file.Scheme != "https" {
			continue
		}
		if audio {
			name, ok := strings.CutPrefix(file.Path, prefix)
			if !ok || file.Host != "archive.org" || strings.Contains(name, "/") || !strings.HasSuffix(strings.ToLower(name), ".mp3") {
				continue
			}
			f.AudioWork = title
		} else if m := digitalEpub.FindStringSubmatch(file.Path); file.Host != base.Host || m == nil || m[1] != epubID || m[2] != epubID {
			continue
		}
		f.ResourceLanguages = codes
	}
}
