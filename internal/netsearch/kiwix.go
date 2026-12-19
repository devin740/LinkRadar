package netsearch

import (
	"context"
	"encoding/xml"
	"net/url"
	"path"
	"strings"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"golang.org/x/text/language"
)

// Only query the OPDS catalog for collections it distributes. Searching
// Wikipedia here returns offline editions, not individual articles.
func kiwixQuery(p Plan) bool {
	for _, v := range p.Variants {
		switch strings.ToLower(strings.TrimSpace(v.Text)) {
		case "wikipedia", "wiktionary", "wikivoyage", "wikibooks", "wikisource", "wikiversity", "wikiquote", "wikinews", "stack overflow", "project gutenberg", "khan academy", "wikihow", "ted talks":
			return true
		}
	}
	return false
}

func kiwix(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	q := url.Values{"q": {kw}, "count": {"24"}}
	lang := c.Language
	if c.Plan != nil {
		lang = c.Plan.Language
	}
	if b, err := language.ParseBase(lang); err == nil && !b.IsPrivateUse() && b.ISO3() != "und" {
		q.Set("lang", b.ISO3())
	}
	r, err := c.Do(ctx, "GET", capabilities["kiwix"].Home+"/catalog/v2/entries?"+q.Encode(), nil, map[string]string{"Accept": "application/atom+xml"})
	if err != nil {
		return nil, err
	}
	return kiwixEntries(r.Body)
}

func kiwixEntries(data []byte) ([]Hit, error) {
	var feed struct {
		XMLName xml.Name `xml:"feed"`
		Entries []struct {
			Title    string `xml:"title"`
			Language string `xml:"language"`
			Links    []struct {
				Href string `xml:"href,attr"`
				Type string `xml:"type,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(data, &feed); err != nil {
		return nil, err
	}
	var hits []Hit
	seen := map[string]bool{}
	for _, entry := range feed.Entries {
		var page, raw string
		for _, l := range entry.Links {
			if l.Type == "text/html" && strings.HasPrefix(l.Href, "https://browse.library.kiwix.org/content/") {
				page = l.Href
			}
			if l.Type == "application/x-zim" && l.Rel == "http://opds-spec.org/acquisition/open-access" && linkid.KiwixMetalink(l.Href) {
				raw = l.Href
			}
		}
		title := squash(entry.Title)
		stem := strings.TrimSuffix(path.Base(raw), ".zim.meta4")
		if title == "" || raw == "" || seen[raw] || page != "https://browse.library.kiwix.org/content/"+stem {
			continue
		}
		l, ok := linkid.ParseDirect(raw)
		if !ok {
			continue
		}
		seen[raw] = true
		h := Hit{Key: hashKey(l.Identity), PageURL: page, Title: title + " · " + stem + " [Kiwix Metalink]", Category: "离线百科", Links: []ingest.CandidateLink{{URI: l.Canonical, Evidence: "publisher"}}}
		if code, err := language.ParseBase(strings.TrimSpace(entry.Language)); err == nil && code.String() != "und" && len(code.String()) == 2 {
			h.Meta.Languages = []ingest.LanguageEvidence{{Aspect: "resource", Language: code.String(), Source: "kiwix", Confidence: 95}}
		}
		hits = append(hits, h)
		if len(hits) == 24 {
			break
		}
	}
	return hits, nil
}
