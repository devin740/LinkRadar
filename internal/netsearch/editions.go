package netsearch

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

func papers(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	// Search the title as one literal phrase. Use the PDF listed in this
	// response, never a URL guessed from a title or a bare abstract.
	client := *c
	client.Interval = max(3*time.Second, c.Interval)
	term := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(kw)
	q := url.Values{"search_query": {`ti:"` + term + `"`}, "max_results": {"12"}}
	r, err := client.Do(ctx, "GET", "https://export.arxiv.org/api/query?"+q.Encode(), nil, map[string]string{"Accept": "application/atom+xml"})
	if err != nil {
		return nil, err
	}
	return paperHits(r.Body)
}

func paperHits(data []byte) ([]Hit, error) {
	var feed struct {
		XMLName xml.Name `xml:"feed"`
		Items   []struct {
			ID    string `xml:"id"`
			Title string `xml:"title"`
			Files []struct {
				Href string `xml:"href,attr"`
				Type string `xml:"type,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if xml.Unmarshal(data, &feed) != nil {
		return nil, errors.New("structure_changed")
	}
	var out []Hit
	for _, r := range feed.Items {
		page := strings.Replace(r.ID, "http://arxiv.org/", "https://arxiv.org/", 1)
		if !strings.HasPrefix(page, "https://arxiv.org/abs/") || strings.TrimSpace(r.Title) == "" {
			continue
		}
		id := strings.TrimPrefix(page, "https://arxiv.org/abs/")
		for _, link := range r.Files {
			raw := strings.Replace(link.Href, "http://arxiv.org/", "https://arxiv.org/", 1)
			if link.Type != "application/pdf" || raw != "https://arxiv.org/pdf/"+id || !linkid.ArxivPDF(raw) {
				continue
			}
			out = append(out, Hit{Key: hashKey(page), PageURL: page, Title: squash(r.Title), Category: "论文", Meta: ingest.Meta{UpstreamType: "arxiv"}, Links: []ingest.CandidateLink{{URI: raw, Evidence: "publisher"}}})
			break
		}
	}
	return out, nil
}

type audioFeed struct {
	Error string
	Books []struct {
		Title, Language string
		Page            string `json:"url_librivox"`
		File            string `json:"url_zip_file"`
	}
}

func audiobooks(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	// Exact titles miss editions with subtitles, e.g. Frankenstein, or
	// The Modern Prometheus. Only the prefix operator is ours.
	q := url.Values{"title": {"^" + regexp.QuoteMeta(kw)}, "format": {"json"}, "limit": {"16"}}
	r, err := c.Do(ctx, http.MethodGet, "https://librivox.org/api/feed/audiobooks?"+q.Encode(), nil, map[string]string{"Accept": "application/json"})
	return audioResponse(r, err)
}

func audioResponse(r *fetch.Response, err error) ([]Hit, error) {
	var data audioFeed
	if err != nil && (r == nil || r.Status != http.StatusNotFound) {
		return nil, err
	}
	// Only the catalog's explicit zero-match response is an empty success.
	// A broken endpoint, malformed HTML, or network error remains a failure.
	malformed := json.Unmarshal(r.Body, &data) != nil
	if !malformed && data.Error == "Audiobooks could not be found" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if malformed {
		return nil, errors.New("structure_changed")
	}
	if data.Error != "" || data.Books == nil {
		return nil, errors.New("structure_changed")
	}
	return audioHits(data), nil
}
func audioHits(data audioFeed) []Hit {
	var out []Hit
	for _, b := range data.Books {
		page, err := url.Parse(b.Page)
		if err != nil || page.Scheme != "https" || page.Host != "librivox.org" || page.User != nil || page.RawQuery != "" || strings.TrimSpace(b.Title) == "" {
			continue
		}
		file, err := url.Parse(b.File)
		if err != nil || file.Scheme != "https" || file.Host != "archive.org" || file.User != nil || file.RawQuery != "" || file.Fragment != "" || strings.Contains(file.Path, "..") || !strings.HasSuffix(file.Path, ".zip") || (!strings.HasPrefix(file.Path, "/download/") && !strings.HasPrefix(file.Path, "/compress/")) {
			continue
		}
		l, ok := linkid.ParseDirect(file.String())
		if !ok {
			continue
		}
		hit := Hit{Key: hashKey(l.Identity), Title: b.Title + " · LibriVox", PageURL: b.Page, Category: "有声书", Links: []ingest.CandidateLink{{URI: l.Canonical, Evidence: "publisher"}}}
		if code := map[string]string{"English": "en", "French": "fr", "German": "de", "Spanish": "es", "Russian": "ru", "Japanese": "ja", "Portuguese": "pt", "Chinese": "zh", "Italian": "it", "Dutch": "nl", "Korean": "ko"}[b.Language]; code != "" {
			hit.Meta.Languages = []ingest.LanguageEvidence{{Aspect: "resource", Language: code, Source: "librivox", Confidence: 95}}
		}
		out = append(out, hit)
	}
	return out
}
