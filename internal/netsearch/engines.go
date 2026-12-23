package netsearch

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

func configured(id, home, api string) Engine {
	home = strings.TrimSuffix(home, "/")
	switch id {
	case "origin":
		return originEngine{}
	case "publishers":
		return originEngine{publishers: true}
	case "swarm":
		return swarmEngine{}
	case "archive":
		return archiveSearch{base: home}
	case "hashdetail":
		return magnetSearch{id, home, home + "/", "search?q=", 2 * time.Second}
	case "hashcards":
		return magnetSearch{id, home, home + "/", "search?keyword=", 3 * time.Second}
	case "hashrows":
		return magnetSearch{id, home, home + "/", "?f=0&c=0_0&q=", 5 * time.Second}
	case "diskjson":
		return &diskjson{home}
	case "sharejson":
		return &sharejson{home}
	case "mediajson":
		return &mediajson{home, api}
	case "pathcards":
		return &pathcards{home}
	case "threadjson":
		return &threadjson{home}
	case "postcards":
		return &listDetail{id: id, name: home, home: home, search: home + "/?cat=&s=%s",
			item: "article.post-item", titleSel: "h2.entry-title a", catSel: "span.meta-cat-dot a", content: "article.post-content"}
	case "modulecards":
		return &listDetail{id: id, name: home, home: home, search: home + "/index.php/vod/search.html?wd=%s",
			item: ".module-card-item", titleSel: ".module-card-item-title a", catSel: ".module-card-item-class", content: ".module-info-main, .down-wrap"}
	case "blogcards":
		return &listDetail{id: id, name: home, home: home, search: home + "/?s=%s",
			item: "article.post", titleSel: ".entry-header h2.entry-title a", content: ".entry-content"}
	case "formlist":
		return &listDetail{id: id, name: home, home: home, method: http.MethodPost, gb18030: true,
			search: home + "/e/search/index.php", form: "show=title%%2Csmalltext&tempid=1&tbname=article&keyboard=%s&submit=",
			item: ".listBox li", titleSel: "h3 a", content: ".contentinfo, .mainleft"}
	case "hashindex", "hashquery", "hashcsv":
		return &endpointCatalog{catalog(id), home}
	}
	if _, ok := capabilities[id]; ok && home != "" {
		return userCatalog{catalog(id), home}
	}
	return nil
}

// ByID indexes engines.
func ByID(list []Engine) map[string]Engine {
	m := map[string]Engine{}
	for _, e := range list {
		m[e.ID()] = e
	}
	return m
}

var reTag = regexp.MustCompile(`<[^>]+>`)

func stripTags(s string) string { return squash(html.UnescapeString(reTag.ReplaceAllString(s, " "))) }

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02", "2006/01/02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1e9 {
		if n > 1e12 {
			n /= 1000
		}
		return time.Unix(n, 0)
	}
	return time.Time{}
}

func titleMatches(title, kw string) bool {
	t := textsearch.Normalize(title)
	if m := numberedName.FindStringSubmatch(kw); m != nil {
		return numberedMatch(t, m)
	}
	for _, term := range strings.Fields(textsearch.Normalize(kw)) {
		if !strings.Contains(t, term) {
			return false
		}
	}
	return true
}

func absURL(base *url.URL, href string) string {
	if base == nil {
		return href
	}
	u, err := base.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	return u.String()
}

// ---------------- generic list → detail page engine ----------------

// listDetail covers sites whose search returns a list of posts and whose share links are on
// each post's page.
type listDetail struct {
	id, name, home string
	method         string // GET (default) or POST
	search         string // URL with %s for the escaped keyword (GET)
	form           string // POST body with %s for the escaped keyword
	gb18030        bool   // site expects the keyword in GB18030
	item           string // result item selector
	titleSel       string // link to the post within the item
	descSel        string
	catSel         string
	content        string // post content region selector(s) on the detail page
	maxDetails     int
}

func (e *listDetail) ID() string   { return e.id }
func (e *listDetail) Name() string { return e.name }
func (e *listDetail) Home() string { return e.home }

func (e *listDetail) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	q := kw
	if e.gb18030 {
		b, err := simplifiedchinese.GB18030.NewEncoder().String(kw)
		if err != nil {
			return nil, err
		}
		q = b
	}
	var doc *goquery.Document
	var base *url.URL
	var err error
	if e.method == http.MethodPost {
		body := fmt.Sprintf(e.form, url.QueryEscape(q))
		resp, rerr := c.Do(ctx, http.MethodPost, e.search, []byte(body), map[string]string{
			"Content-Type": "application/x-www-form-urlencoded", "Accept": browserAccept, "Referer": e.home, "Origin": strings.TrimSuffix(e.home, "/")})
		if rerr != nil {
			return nil, rerr
		}
		doc, base, err = parseDoc(resp)
	} else {
		doc, base, err = c.Doc(ctx, fmt.Sprintf(e.search, url.QueryEscape(q)), e.home)
	}
	if err != nil {
		return nil, err
	}
	var hits []Hit
	seen := map[string]bool{}
	doc.Find(e.item).Each(func(_ int, s *goquery.Selection) {
		a := s.Find(e.titleSel).First()
		title := squash(a.Text())
		if title == "" {
			title = squash(a.AttrOr("title", ""))
		}
		href := absURL(base, a.AttrOr("href", ""))
		if title == "" || href == "" || seen[href] || !titleMatches(title, kw) {
			return
		}
		seen[href] = true
		h := Hit{Key: hashKey(href), Title: title, PageURL: href}
		if e.descSel != "" {
			h.Content = squash(s.Find(e.descSel).First().Text())
		}
		if e.catSel != "" {
			h.Category = squash(s.Find(e.catSel).First().Text())
		}
		hits = append(hits, h)
	})
	slog.Debug("netsearch list", "engine", e.id, "items", doc.Find(e.item).Length(), "hits", len(hits))
	max := e.maxDetails
	if max <= 0 {
		max = 12
	}
	return detailLinks(ctx, c, hits, max, e.content, e.home), nil
}

// ---------------- diskjson: JSON search API ----------------

type diskjson struct{ home string }

func (engine diskjson) ID() string   { return "diskjson" }
func (engine diskjson) Name() string { return engine.home }
func (engine diskjson) Home() string { return engine.home }

func (engine diskjson) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 3 && ctx.Err() == nil; page++ {
		body, _ := json.Marshal(map[string]any{"page": page, "q": kw, "user": "", "exact": false, "user_distinct": false, "format": []string{},
			"share_time": "", "share_year": "", "size": 30, "order": "", "type": "", "search_ticket": "", "exclude_user": []string{},
			"adv_params": map[string]any{"wechat_pwd": "", "search_code": "", "platform": "pc", "fp_data": "", "automated": "0"}})
		resp, err := c.Do(ctx, http.MethodPost, engine.home+"/v1/search/disk", body, map[string]string{
			"Content-Type": "application/json", "Accept": "application/json, text/plain, */*", "Origin": engine.home, "Referer": engine.home + "/search"})
		if err != nil {
			firstErr = err
			break
		}
		var r struct {
			Code int `json:"code"`
			Data struct {
				List []struct {
					DiskID     string `json:"disk_id"`
					DiskName   string `json:"disk_name"`
					DiskPass   string `json:"disk_pass"`
					Files      string `json:"files"`
					SharedTime string `json:"shared_time"`
					Link       string `json:"link"`
				} `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(resp.Body, &r); err != nil {
			firstErr = fmt.Errorf("diskjson: %w", err)
			break
		}
		for _, it := range r.Data.List {
			l, ok := Link(it.Link, it.DiskPass)
			if !ok {
				continue
			}
			hits = append(hits, Hit{Key: "d" + it.DiskID, Title: stripTags(it.DiskName), Content: cut(stripTags(it.Files), 1000),
				Published: parseTime(it.SharedTime), Links: []ingestLink{l}})
		}
		if len(r.Data.List) < 30 {
			break
		}
	}
	if len(hits) == 0 {
		return nil, firstErr
	}
	return hits, nil
}

// ---------------- sharejson: search API answering an HTML fragment ----------------

type sharejson struct{ home string }

func (engine sharejson) ID() string   { return "sharejson" }
func (engine sharejson) Name() string { return engine.home }
func (engine sharejson) Home() string { return engine.home }

func (engine sharejson) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 3 && ctx.Err() == nil; page++ {
		v := url.Values{"requestID": {""}, "mode": {"90002"}, "scope_content": {"0"}, "stype": {""}, "wd": {kw}, "uk": {""},
			"page": {strconv.Itoa(page)}, "limit": {"20"}, "screen_filetype": {""}}
		resp, err := c.Do(ctx, http.MethodPost, engine.home+"/api/Core/search2?"+v.Encode(), nil, map[string]string{
			"Accept": "application/json, text/plain, */*", "Origin": engine.home, "X-Requested-With": "XMLHttpRequest",
			"Referer": engine.home + "/index/user/s?wd=" + url.QueryEscape(kw)})
		if err != nil {
			firstErr = err
			break
		}
		var r struct {
			Data string `json:"data"` // "code" is sometimes a number, sometimes a string
		}
		if err := json.Unmarshal(resp.Body, &r); err != nil {
			firstErr = fmt.Errorf("sharejson: %w", err)
			break
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader("<div>" + r.Data + "</div>"))
		if err != nil {
			break
		}
		n := 0
		doc.Find("div.layui-card[data-qid]").Each(func(_ int, card *goquery.Selection) {
			n++
			a := card.Find(`a[onclick*="open_sid"]`).First()
			title := squash(a.Text())
			link := decodeShareURL(a.AttrOr("url", ""))
			l, ok := Link(link, a.AttrOr("pa", ""))
			if title == "" || !ok {
				return
			}
			hits = append(hits, Hit{Key: card.AttrOr("data-qid", "") + a.AttrOr("id", ""), Title: title,
				Content: squash(card.Find("p.result").First().Text()), Links: []ingestLink{l}})
		})
		if n < 20 {
			break
		}
	}
	if len(hits) == 0 {
		return nil, firstErr
	}
	return hits, nil
}

// decodeShareURL reads a share URL that a site may give plainly or base64-encoded.
func decodeShareURL(v string) string {
	v = strings.TrimSpace(html.UnescapeString(v))
	if v == "" || strings.HasPrefix(strings.ToLower(v), "http") {
		return v
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(v); err == nil {
			s := strings.TrimSpace(string(b))
			if strings.HasPrefix(s, "http") {
				return s
			}
			if strings.Contains(s, ".") && !strings.ContainsAny(s, " \n") {
				return "https://" + strings.TrimLeft(s, "/")
			}
		}
	}
	return ""
}

type mediajson struct{ home, api string }

func (engine mediajson) ID() string   { return "mediajson" }
func (engine mediajson) Name() string { return engine.home }
func (engine mediajson) Home() string { return engine.home }

func (engine mediajson) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 4 && ctx.Err() == nil; page++ {
		h, n, err := engine.page(ctx, c, kw, page)
		if err != nil {
			firstErr = err
			break
		}
		hits = append(hits, h...)
		if n < 10 {
			break
		}
	}
	if len(hits) == 0 {
		return nil, firstErr
	}
	return hits, nil
}

// the API only accepts the page size its web client uses (10)
func (engine mediajson) page(ctx context.Context, c *Client, kw string, page int) ([]Hit, int, error) {
	body, _ := json.Marshal(map[string]any{"title": kw, "page": page, "size": 10})
	resp, err := c.Do(ctx, http.MethodPost, engine.api+"/api/media/search", body, map[string]string{
		"Content-Type": "application/json", "Accept": "application/json, text/plain, */*", "Origin": engine.home, "Referer": engine.home + "/"})
	if err != nil {
		return nil, 0, err
	}
	var r struct {
		Data []struct {
			ID        int    `json:"id"`
			Title     string `json:"title"`
			Content   string `json:"content"`
			Link      string `json:"link"`
			Tags      string `json:"tags"`
			CreatedAt string `json:"created_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.Body, &r); err != nil {
		return nil, 0, fmt.Errorf("mediajson: %w", err)
	}
	var hits []Hit
	for _, it := range r.Data {
		l, ok := Link(it.Link, "")
		if !ok {
			continue
		}
		hits = append(hits, Hit{Key: strconv.Itoa(it.ID), Title: stripTags(it.Title), Content: cut(stripTags(it.Content), 1000),
			Category: it.Tags, Published: parseTime(it.CreatedAt), Links: []ingestLink{l}})
	}
	return hits, len(r.Data), nil
}

// ---------------- pathcards: result list carries the links ----------------

type pathcards struct{ home string }

func (engine pathcards) ID() string   { return "pathcards" }
func (engine pathcards) Name() string { return engine.home }
func (engine pathcards) Home() string { return engine.home }

var reAnyURL = regexp.MustCompile(`https?://[^\s"'<>]+`)

func (engine pathcards) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 2 && ctx.Err() == nil; page++ {
		doc, _, err := c.Doc(ctx, fmt.Sprintf(engine.home+"/s/%d/%s", page, url.PathEscape(kw)), engine.home+"/")
		if err != nil {
			firstErr = err
			break
		}
		n := 0
		doc.Find(".search-list .item").Each(func(_ int, it *goquery.Selection) {
			n++
			a := it.Find(".name a.open").First()
			title := squash(a.Text())
			raw := decodeShareURL(a.AttrOr("data-url", ""))
			copyText := html.UnescapeString(it.Find("a.copy[data-code]").First().AttrOr("data-code", ""))
			if raw == "" {
				raw = reAnyURL.FindString(copyText)
			}
			l, ok := Link(raw, a.AttrOr("data-code", ""))
			if title == "" || !ok {
				return
			}
			h := Hit{Key: a.AttrOr("data-id", ""), Title: title, Links: []ingestLink{l}}
			h.Published = parseTime(squash(it.Find(".atips").First().Text()))
			h.Content = strings.TrimPrefix(squash(it.Find(".atips").Eq(1).Text()), "【内容】：")
			hits = append(hits, h)
		})
		if n == 0 {
			break
		}
	}
	if len(hits) == 0 {
		return nil, firstErr
	}
	return hits, nil
}

type threadjson struct{ home string }

func (engine threadjson) ID() string   { return "threadjson" }
func (engine threadjson) Name() string { return engine.home }
func (engine threadjson) Home() string { return engine.home }

func (engine threadjson) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	resp, err := c.Do(ctx, http.MethodGet, engine.home+"/search/api/search.php?"+url.Values{"q": {kw}}.Encode(), nil,
		map[string]string{"Accept": "application/json, text/plain, */*", "Referer": engine.home + "/"})
	if err != nil {
		return nil, err
	}
	var r struct {
		OK   bool `json:"ok"`
		Data struct {
			Hits []struct {
				Subject   string `json:"subject"`
				ThreadURL string `json:"thread_url"`
			} `json:"hits"`
		} `json:"data"`
	}
	if err := json.Unmarshal(resp.Body, &r); err != nil {
		return nil, fmt.Errorf("threadjson: %w", err)
	}
	base, _ := url.Parse(engine.home + "/")
	var hits []Hit
	for _, h := range r.Data.Hits {
		t := stripTags(h.Subject)
		u := absURL(base, h.ThreadURL)
		if t == "" || u == "" || !titleMatches(t, kw) {
			continue
		}
		hits = append(hits, Hit{Key: hashKey(u), Title: t, PageURL: u})
	}
	return detailLinks(ctx, c, hits, 12, "div.message[isfirst='1'], .message", engine.home+"/"), nil
}
