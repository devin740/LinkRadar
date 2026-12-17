package metadata

import (
	"encoding/xml"
	"net/url"
	"strconv"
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
			Title    string `xml:"title"`
			Language string `xml:"language"`
			Links    []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
				Type string `xml:"type,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if xml.Unmarshal(body, &feed) != nil || len(feed.Entries) > 100 {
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
		k := KiwixRecord{Document: Document{page, title, "Kiwix", page, strings.ToLower(clean(x.Language, 24))}, Metalink: descriptor}
		used := map[string]bool{}
		for _, raw := range strings.Split(k.Language, ",") {
			b, err := language.ParseBase(strings.TrimSpace(raw))
			if code := b.String(); err == nil && len(code) == 2 && !used[code] {
				k.Codes = append(k.Codes, code)
				used[code] = true
			}
		}
		out = append(out, k)
	}
	if len(feed.Entries) > 0 && len(out) == 0 {
		return nil, errFormat
	}
	return out, nil
}

// Rotate two locale-specific pages with an unfiltered page. Keep the
// global position across preference changes. Poll one page per run.
func (f Feed) KiwixRequest(c Cursor, preferred string, limit int) (string, Cursor, bool, error) {
	if f.ID != "kiwix" || c.Offset < 0 || c.Offset > 10000000 || c.PreferredOffset < 0 || c.PreferredOffset > 10000000 || c.PreferredTurns < 0 || c.PreferredTurns > 2 {
		return "", c, false, errFormat
	}
	if limit < 1 || limit > 100 {
		limit = 100
	}
	b, err := language.ParseBase(preferred)
	if err != nil || len(b.String()) != 2 {
		preferred = ""
	}
	if c.Preferred != preferred {
		c.Preferred, c.PreferredOffset, c.PreferredTurns = preferred, 0, 0
	}
	c.ETag, c.Modified = "", ""
	q := url.Values{"count": {strconv.Itoa(limit)}}
	local := preferred != "" && c.PreferredTurns < 2
	if local {
		q.Set("lang", b.ISO3())
		q.Set("start", strconv.Itoa(c.PreferredOffset))
		c.PreferredOffset += limit
		c.PreferredTurns++
	} else {
		q.Set("start", strconv.Itoa(c.Offset))
		c.Offset += limit
		c.PreferredTurns = 0
	}
	return f.Endpoint + "?" + q.Encode(), c, local, nil
}
