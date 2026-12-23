package netsearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

type Capability struct {
	Name, Language, Category string
	Limit                    int
}

var capabilities = map[string]Capability{
	"arxiv":      {"User source", "", "document", 1},
	"kiwix":      {"User source", "", "book", 1},
	"librivox":   {"User source", "", "book", 1},
	"modrinth":   {"User source", "", "game", 2},
	"gutendex":   {"User source", "", "book", 1},
	"zenodo":     {"User source", "", "dataset", 1},
	"commons":    {"User source", "", "all", 1},
	"openverse":  {"User source", "", "music", 1},
	"hashquery":  {"Custom API", "", "all", 1},
	"hashindex":  {"Custom API", "", "all", 1},
	"hashcsv":    {"Custom API", "", "all", 2},
	"torznab":    {"Torznab", "", "all", 2},
	"origin":     {"LinkRadar · 原站复查", "", "all", 24},
	"publishers": {"LinkRadar · 发行目录", "", "all", 14},
	"swarm":      {"LinkRadar · DHT 元数据复查", "", "all", 8},
	"archive":    {"User source", "", "all", 6},
	"japan":      {"User source", "ja", "book", 3},
	"releases":   {"User source", "", "software", 4},
	"webtorrent": {"User source", "", "video", 1},
	"ubuntu":     {"User source", "", "software", 2},
	"searxng":    {"SearXNG", "", "all", 3},
}

func International(id string) bool { _, ok := capabilities[id]; return ok }

type catalog string

func (a catalog) ID() string   { return string(a) }
func (a catalog) Name() string { return capabilities[a.ID()].Name }
func (a catalog) Home() string {
	if a == "torznab" {
		return TorznabURL()
	}
	if a == "searxng" {
		return SearxURL()
	}
	return ""
}
func SearxURL() string {
	u, e := url.Parse(os.Getenv("LR_SEARXNG_URL"))
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/search" {
		return ""
	}
	return u.String()
}
func (a catalog) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	return a.searchAt(ctx, c, kw, a.Home())
}

type userCatalog struct {
	catalog
	url string
}

func (a userCatalog) Home() string { return a.url }
func (a userCatalog) Name() string { return a.url }
func (a userCatalog) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	return a.searchAt(ctx, c, kw, a.url)
}

func (a catalog) searchAt(ctx context.Context, c *Client, kw, home string) ([]Hit, error) {
	if home == "" {
		return nil, errors.New("not_configured")
	}
	if a == "kiwix" {
		return kiwix(ctx, c, kw, home)
	}
	if a == "arxiv" {
		return papers(ctx, c, kw, home)
	}
	if a == "librivox" {
		return audiobooks(ctx, c, kw, home)
	}
	if a == "modrinth" {
		return mods(ctx, c, kw, home)
	}
	if OpenCatalog(a.ID()) {
		return a.open(ctx, c, kw, home)
	}
	switch a {
	case "torznab":
		return a.magnets(ctx, c, kw)
	case "releases":
		return releases(ctx, c, kw, home)
	case "japan":
		var data struct{ List []japanItem }
		err := c.json(ctx, home+"/api/item/search/jps-cross?size=8&keyword="+url.QueryEscape(kw), &data)
		if err != nil {
			return nil, err
		}
		if data.List == nil {
			return nil, errors.New("structure_changed")
		}
		return japanHits(data.List), nil
	case "searxng":
		return searx(ctx, c, home, kw)
	}
	u, _ := url.Parse(home)
	if a == "ubuntu" && u.Hostname() == "ubuntu.com" {
		if v := qualifier(version, kw); v != "" {
			m := regexp.MustCompile(`^[0-9]{2}\.(?:04|10)`).FindString(v)
			if m == "" {
				return nil, nil
			}
			host := "releases.ubuntu.com"
			if qualifier(arch, kw) == "arm64" {
				host = "cdimage.ubuntu.com/releases"
				m += "/release"
			}
			u, _ = url.Parse("https://" + host + "/" + m + "/")
		}
	}
	doc, err := c.publicPage(ctx, u)
	if err != nil {
		return nil, err
	}
	return catalogFiles(u, doc, kw), nil
}

func (c *Client) json(ctx context.Context, raw string, dst any) error {
	r, e := c.Do(ctx, http.MethodGet, raw, nil, map[string]string{"Accept": "application/json"})
	if e != nil {
		return e
	}
	if json.Unmarshal(r.Body, dst) != nil {
		return errors.New("structure_changed")
	}
	return nil
}

func (c *Client) publicPage(ctx context.Context, u *url.URL) (*goquery.Document, error) {
	if u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" {
		return nil, errors.New("invalid_page")
	}
	if _, err := c.Fetch.ValidateURL(u.String(), nil); err != nil {
		return nil, err
	}
	interval, err := crawler.RobotsGate(c.Pool, c.Fetch)(ctx, u, max(time.Second, c.Interval))
	if err != nil {
		return nil, err
	}
	if !c.claim() {
		return nil, errors.New("budget_exhausted")
	}
	r, err := c.Fetch.Do(ctx, u.String(), fetch.Options{NoRedirect: true, RequestInterval: interval, Timeout: 10 * time.Second, MaxWait: 10 * time.Second, MaxBytes: 2 << 20, AllowedHosts: []string{u.Hostname()}, Header: c.headers(nil)})
	if err != nil {
		return nil, err
	}
	d, _, err := parseDoc(r)
	return d, err
}

func catalogFiles(base *url.URL, d *goquery.Document, kw string) []Hit {
	var hits []Hit
	seen := map[string]bool{}
	d.Find("a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		u, e := base.Parse(a.AttrOr("href", ""))
		if e != nil || u.User != nil {
			return true
		}
		title := u.Path
		category := "软件"
		if base.Hostname() == "webtorrent.io" {
			if u.Scheme != "magnet" && (u.Scheme != "https" || !strings.HasSuffix(u.Path, ".torrent") || (u.Hostname() != "webtorrent.io" && u.Hostname() != "bitlove.org")) {
				return true
			}
			title = squash(a.Closest("li").Text())
			if title == "" {
				title = squash(a.Parent().Text())
			}
			if i := strings.Index(title, "("); i > 0 {
				title = strings.TrimSpace(title[:i])
			}
			category = "电影"
		} else {
			if u.Scheme != "https" || (u.Hostname() != "releases.ubuntu.com" && u.Hostname() != "cdimage.ubuntu.com") || (!strings.HasSuffix(u.Path, ".iso") && !strings.HasSuffix(u.Path, ".torrent")) || !fits(kw, u.Path) {
				return true
			}
			title = path.Base(u.Path)
		}
		l, err := linkid.Parse(u.String())
		if err != nil || seen[l.Identity] || title == "" {
			return true
		}
		seen[l.Identity] = true
		hits = append(hits, Hit{Key: hashKey(l.Identity), PageURL: base.String(), Title: title, Category: category, Links: []ingest.CandidateLink{{URI: u.String(), Evidence: "publisher"}}})
		return len(hits) < 32
	})
	return hits
}

type japanItem struct {
	ID     string          `json:"id"`
	Name   json.RawMessage `json:"name"`
	Common struct{ Title, ContentsRightsType json.RawMessage }
}

func firstText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
		return list[0]
	}
	var obj struct{ Ja, En string }
	if json.Unmarshal(raw, &obj) == nil {
		if obj.Ja != "" {
			return obj.Ja
		}
		return obj.En
	}
	return ""
}

var itemID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,180}$`)

func japanHits(items []japanItem) []Hit {
	var out []Hit
	for _, i := range items {
		title := firstText(i.Common.Title)
		if title == "" {
			title = firstText(i.Name)
		}
		if !itemID.MatchString(i.ID) || title == "" {
			continue
		}
		out = append(out, Hit{Title: cut(title, 200), PageURL: "https://jpsearch.go.jp/item/" + i.ID, Reference: true, Rights: cut(firstText(i.Common.ContentsRightsType), 96)})
	}
	return out
}

var repoName = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*/[a-zA-Z0-9_.-]+$`)

type release struct {
	ID                int64
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []struct {
		ID          int64
		Name, State string
		Download    string `json:"browser_download_url"`
	}
}

func releaseHits(repo, kw string, r release) []Hit {
	var hits []Hit
	if r.Draft || r.Prerelease || !repoName.MatchString(repo) || r.ID <= 0 {
		return nil
	}
	for _, file := range r.Assets {
		if file.State != "uploaded" || file.ID < 1 || !fits(kw, file.Name+" "+r.Tag) || strings.ContainsAny(file.Name, "/\\") {
			continue
		}
		u, e := url.Parse(file.Download)
		if e != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Path != "/"+repo+"/releases/download/"+r.Tag+"/"+file.Name {
			continue
		}
		if l, ok := Link(file.Download, ""); ok {
			hits = append(hits, Hit{Key: fmt.Sprintf("%d-%d", r.ID, file.ID), PageURL: "https://github.com/" + repo + "/releases/tag/" + url.PathEscape(r.Tag), Title: repo + " " + r.Tag + " " + file.Name, Category: "软件", Links: []ingest.CandidateLink{l}})
		}
		if len(hits) == 8 {
			break
		}
	}
	return hits
}
func releases(ctx context.Context, c *Client, kw, home string) ([]Hit, error) {
	words := entityTerms(kw)
	if len(words) == 0 {
		return nil, nil
	}
	var repos struct {
		Items []struct {
			FullName string `json:"full_name"`
		}
	}
	if err := c.json(ctx, home+"/search/repositories?per_page=2&q="+url.QueryEscape(strings.Join(words, " ")+" in:name"), &repos); err != nil {
		return nil, err
	}
	if repos.Items == nil {
		return nil, errors.New("structure_changed")
	}
	var hits []Hit
	for _, repo := range repos.Items[:min(2, len(repos.Items))] {
		name := repo.FullName
		if !repoName.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, "/.") {
			continue
		}
		hits = append(hits, Hit{Title: name, PageURL: "https://github.com/" + name, Reference: true, Content: strings.Join(words, " ")})
		var rel []release
		if err := c.json(ctx, home+"/repos/"+name+"/releases?per_page=5", &rel); err != nil {
			return hits, err
		}
		for _, r := range rel {
			if h := releaseHits(name, kw, r); len(h) > 0 {
				hits = append(hits, h...)
				break
			}
		}
	}
	return hits, nil
}

// Only inspect allowlisted public pages. The configured endpoint's trust
// boundary never applies to results.
func searx(ctx context.Context, c *Client, base, kw string) ([]Hit, error) {
	var results struct{ Results []struct{ URL string } }
	engines := os.Getenv("LR_SEARXNG_ENGINES")
	hosts := strings.Split(os.Getenv("LR_SEARXNG_HOSTS"), ",")
	if engines == "" || hosts[0] == "" {
		return nil, errors.New("not_configured")
	}
	q := url.Values{"q": {kw}, "language": {c.Language}, "format": {"json"}, "engines": {engines}}
	if err := c.json(ctx, base+"?"+q.Encode(), &results); err != nil {
		return nil, err
	}
	if results.Results == nil {
		return nil, errors.New("structure_changed")
	}
	outbound := *c
	outbound.Fetch = c.Fetch.PublicOnly()
	var out []Hit
	pages := 0
	for _, r := range results.Results {
		u, err := url.Parse(r.URL)
		if err != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" || u.User != nil || !allowedHost(hosts, u.Host) {
			continue
		}
		pages++
		d, err := outbound.publicPage(ctx, u)
		if err != nil {
			return out, err
		}
		title := squash(d.Find("title").First().Text())
		if title != "" {
			links := LinksIn(d.Selection)
			if len(links) > 0 {
				out = append(out, Hit{PageURL: u.String(), Title: title, Links: links[:min(8, len(links))]})
			}
		}
		if pages == 2 {
			break
		}
	}
	return out, nil
}
func allowedHost(hosts []string, host string) bool {
	for _, v := range hosts {
		if v != "" && v == host {
			return true
		}
	}
	return false
}

// ReleaseAssets uses the same validation and release/asset identity as a
// foreground search. A cursor changes only after successful ingestion.
func ReleaseAssets(repo string, body []byte) (int64, []Hit, error) {
	var releases []release
	if json.Unmarshal(body, &releases) != nil || releases == nil || !repoName.MatchString(repo) {
		return 0, nil, errors.New("structure_changed")
	}
	for _, r := range releases {
		if !r.Prerelease && !r.Draft && r.ID > 0 {
			return r.ID, releaseHits(repo, "", r), nil
		}
	}
	return 0, nil, nil
}
func SearxReady() bool {
	return SearxURL() != "" && strings.TrimSpace(os.Getenv("LR_SEARXNG_ENGINES")) != "" && strings.TrimSpace(os.Getenv("LR_SEARXNG_HOSTS")) != ""
}
