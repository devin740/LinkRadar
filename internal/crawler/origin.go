package crawler

import (
	"context"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// OriginURL admits only canonical public HTML routes already visited by the
// crawler. A share, a signed URL or a keyword URL is never a routing hint.
func OriginURL(raw, host string, exclusions []string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil ||
		textsearch.SensitiveKeyword(strings.ReplaceAll(u.Path, "/", " ")) || !Crawlable(u) || Normalize(nil, raw) != raw || HostKey(u) != host {
		return nil
	}
	if _, err := linkid.Parse(raw); err == nil {
		return nil
	}
	for _, h := range exclusions {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if u.Hostname() == h || strings.HasSuffix(u.Hostname(), "."+h) || host == h {
			return nil
		}
	}
	return u
}

// Keep bounded tokens, never an HTML body. Pages without a link can acquire
// their first distribution between crawling and the next interactive lookup.
func (c *Crawler) indexOrigin(ctx context.Context, it item, m pageMeta) error {
	var tokens []string
	if OriginURL(it.URL, it.Host, c.exclude) != nil && !reJunkPage.MatchString(m.Title) {
		tokens = textsearch.DocTokens(cut(m.Title+" "+m.H1+" "+m.Keywords+" "+m.Description+" "+m.Text, 1200))
		tokens = tokens[:min(384, len(tokens))]
	}
	_, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier SET origin_terms=array_to_tsvector($2::text[])
	WHERE url=$1 AND origin_terms IS DISTINCT FROM array_to_tsvector($2::text[])`, it.URL, tokens)
	return err
}

// ExtractOrigin uses only the just-fetched document. Reuse the crawler's row
// grouping, book title recovery, evidence and link recognition.
func ExtractOrigin(u *url.URL, doc *goquery.Document, probe func(*url.URL) *fetch.Response) []ingest.Candidate {
	m := readPage(doc)
	if reJunkPage.MatchString(m.Title) {
		return nil
	}
	it := item{URL: u.String(), Host: HostKey(u), IsHome: u.Path == "/"}
	return pageCandidates(it, siteInfo{}, pageLinks(u, doc, probe), m)
}
