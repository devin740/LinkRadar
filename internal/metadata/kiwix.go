package metadata

import (
	"encoding/xml"
	"strings"

	"github.com/devin740/LinkRadar/internal/linkid"
	"golang.org/x/text/language"
)

// Kiwix exposes both a browser reference and, for some works, an
// acquisition link. Never derive a file URL by rewriting a reference.
type KiwixRecord struct {
	Document
	Metalink string
	Codes    []string
}

func ParseKiwix(body []byte) ([]KiwixRecord, error) {
	var feed struct {
		XMLName xml.Name `xml:"feed"`
		Entries []struct {
			Title     string   `xml:"title"`
			Languages []string `xml:"language"`
			Links     []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
				Type string `xml:"type,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if xml.Unmarshal(body, &feed) != nil || len(feed.Entries) > kiwixPageSize {
		return nil, errFormat
	}
	var out []KiwixRecord
	seen := map[string]bool{}
	for _, x := range feed.Entries {
		var page, descriptor string
		for _, l := range x.Links {
			if p := official(l.Href, "browse.library.kiwix.org", "/content/"); p != "" {
				page = p
			}
			if l.Rel == "http://opds-spec.org/acquisition/open-access" && l.Type == "application/x-zim" && linkid.KiwixMetalink(l.Href) {
				descriptor = l.Href
			}
		}
		title := clean(x.Title, 240)
		if page == "" || title == "" || len(page) > 480 || seen[page] {
			continue
		}
		seen[page] = true
		// Pair links only within a single entry and for the same edition.
		if descriptor != "" && !strings.HasSuffix(descriptor, "/"+strings.TrimPrefix(page, "https://browse.library.kiwix.org/content/")+".zim.meta4") {
			descriptor = ""
		}
		k := KiwixRecord{Document: Document{page, title, "Kiwix", page, ""}, Metalink: descriptor}
		used := map[string]bool{}
		// OPDS may repeat dc:language or use comma-separated ISO 639 codes.
		// Never parse a truncated token or infer audio tracks from a catalogue.
		multi := strings.Contains(page, "_mul_")
		for _, raw := range strings.FieldsFunc(strings.ToLower(strings.Join(x.Languages, ",")), func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
			if raw == "mul" {
				multi = true
			}
			if len(raw) > 3 {
				continue
			}
			b, err := language.ParseBase(strings.TrimSpace(raw))
			if code := language.Make(b.String()).String(); err == nil && len(code) == 2 && !used[code] {
				k.Codes = append(k.Codes, code)
				used[code] = true
			}
		}
		switch {
		case multi || len(k.Codes) > 1:
			k.Language = "mul"
		case len(k.Codes) == 1:
			k.Language = k.Codes[0]
		}
		out = append(out, k)
	}
	if len(feed.Entries) > 0 && len(out) == 0 {
		return nil, errFormat
	}
	return out, nil
}
