package netsearch

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"github.com/devin740/LinkRadar/internal/metadata"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// A single operator-configured endpoint. Never follow redirects or expose
// a key-bearing request URL, an enclosure URL or the original tracker list.
func TorznabURL() string {
	u, err := url.Parse(strings.TrimSpace(os.Getenv("LR_TORZNAB_URL")))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/api") {
		return ""
	}
	return u.String()
}

const maxMagnets = 50

func (a catalog) magnets(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	if c == nil || c.Background || textsearch.SensitiveKeyword(kw) {
		return nil, nil
	}
	kw = strings.TrimSpace(kw)
	if kw == "" {
		return nil, nil
	}
	return a.requestMagnets(ctx, c, kw, a.Home())
}

type endpointCatalog struct {
	catalog
	home string
}

func (e *endpointCatalog) Name() string { return e.home }
func (e *endpointCatalog) Home() string { return e.home }
func (e *endpointCatalog) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	if c == nil || c.Background || strings.TrimSpace(kw) == "" || textsearch.SensitiveKeyword(kw) {
		return nil, nil
	}
	return e.requestMagnets(ctx, c, strings.TrimSpace(kw), e.home)
}
func (a catalog) requestMagnets(ctx context.Context, c *Client, kw, endpoint string) ([]Hit, error) {
	q := url.Values{"q": {kw}}
	accept := "application/json"
	headers := map[string]string{}
	if a == "hashquery" {
		endpoint += "/v2/search"
		q.Set("s", "50")
		q.Set("sf", "title")
	} else if a == "hashindex" {
		endpoint += "/api/v1/search"
		q.Set("limit", "50")

	} else if a == "torznab" {
		q.Set("t", "search")
		q.Set("limit", strconv.Itoa(maxMagnets))
		if k := os.Getenv("LR_TORZNAB_API_KEY"); k != "" {
			q.Set("apikey", k)
		}
		accept = "application/rss+xml, application/xml"
	} else {
		endpoint += "/service/search"
		q.Set("size", strconv.Itoa(maxMagnets))
	}
	headers["Accept"] = accept
	r, err := c.Do(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil, headers)
	if a == "hashindex" && r != nil && c.Pool != nil && r.Header.Get("X-RateLimit-Remaining") == "0" {
		_, _ = c.Pool.Exec(ctx, `UPDATE discovery_quota SET used=1000 WHERE family='hashindex' AND bucket=date_trunc('day',now())`)
	}
	if err != nil {
		return nil, err
	}
	return parseMagnetResults(a, r.Body, endpoint)
}

type magnetRow struct {
	Name  string `json:"name" xml:"title"`
	Hash  string `json:"infohash" xml:"infohash"`
	Size  int64  `json:"size_bytes" xml:"size"`
	Link  string `json:"-" xml:"link"`
	Attrs []struct {
		Key   string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `json:"-" xml:"attr"`
}

func parseMagnetResults(a catalog, body []byte, origin ...string) ([]Hit, error) {
	endpoint := a.Home()
	if len(origin) > 0 && a != "torznab" {
		endpoint = origin[0]
	}
	var rows []magnetRow
	if a == "hashquery" || a == "hashindex" {
		data, e := metadata.ParseObservations(a.ID(), body)
		if e != nil {
			return nil, errors.New("structure_changed")
		}
		var hits []Hit
		for _, row := range data {
			if len(hits) >= maxMagnets {
				break
			}
			uri := "magnet:?xt=urn:btih:" + row.Hash + "&dn=" + url.QueryEscape(row.Title)
			hits = append(hits, Hit{Key: "btih:" + row.Hash, Title: row.Title, PageURL: endpoint, Meta: ingest.Meta{Size: row.Size, Upstream: a.ID(), UpstreamType: row.Origin}, Links: []ingest.CandidateLink{{URI: uri, Evidence: "search_" + a.ID()}}})
		}
		return hits, nil
	}
	if a == "torznab" {
		var feed struct {
			XMLName xml.Name `xml:"rss"`
			Channel *struct {
				Items []magnetRow `xml:"item"`
			} `xml:"channel"`
		}
		if xml.Unmarshal(body, &feed) != nil || feed.Channel == nil {
			return nil, errors.New("structure_changed")
		}
		rows = feed.Channel.Items
	} else {
		var page struct {
			Torrents []magnetRow `json:"torrents"`
		}
		if json.Unmarshal(body, &page) != nil || page.Torrents == nil {
			return nil, errors.New("structure_changed")
		}
		rows = page.Torrents
	}
	seen := map[string]bool{}
	var hits []Hit
	for _, row := range rows {
		if len(hits) >= maxMagnets {
			break
		}
		for _, attr := range row.Attrs {
			switch strings.ToLower(attr.Key) {
			case "magneturl":
				row.Link = attr.Value
			case "infohash":
				row.Hash = attr.Value
			case "size":
				row.Size, _ = strconv.ParseInt(attr.Value, 10, 64)
			}
		}
		if row.Hash == "" {
			l, err := linkid.Parse(row.Link)
			if err != nil || l.Provider != linkid.Magnet || !strings.HasPrefix(l.Identity, "btih:") {
				continue
			}
			row.Hash = l.ShareID
		}
		h, ok := linkid.NormalizeBTIH(row.Hash)
		title := cut(squash(row.Name), 200)
		if !ok || seen[h] || h == strings.Repeat("0", 40) || title == "" {
			continue
		}
		seen[h] = true
		uri := "magnet:?xt=urn:btih:" + h + "&dn=" + url.QueryEscape(title)
		hits = append(hits, Hit{Key: "btih:" + h, Title: title, PageURL: endpoint, Meta: ingest.Meta{Size: max(0, row.Size)}, Links: []ingest.CandidateLink{{URI: uri, Evidence: "search_" + a.ID()}}})
	}
	return hits, nil
}
