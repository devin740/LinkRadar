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

// All returns every built-in engine.
func All() []Engine {
	return []Engine{
		originEngine{}, originEngine{publishers: true}, swarmEngine{}, catalog("torrentscsv"), catalog("gutendex"), catalog("kiwix"), catalog("modrinth"), catalog("commons"), catalog("zenodo"), catalog("openverse"), catalog("librivox"), catalog("arxiv"), catalog("torznab"), catalog("knaben"), catalog("bitsearch"),
		catalog("ubuntu"), catalog("webtorrent"), catalog("japan"), catalog("releases"), catalog("searxng"),
		archiveSearch{base: "https://archive.org"},
		magnetSearch{"xcili", "ØMagnet xcili.net", "https://xcili.net/", "search?q=", 2 * time.Second},
		magnetSearch{"lemonto", "磁力柠檬 lemonto.top", "https://lemonto.top/", "search?keyword=", 3 * time.Second},
		magnetSearch{"nyaa", "Nyaa nyaa.si", "https://nyaa.si/", "?f=0&c=0_0&q=", 5 * time.Second},
		&melost{}, &yunso{}, &meitizy{}, &xykmovie{}, &lou1{},
		&listDetail{id: "dyyjpro", name: "电影云集 dyyjpro.com", home: "https://dyyjpro.com/", search: "https://dyyjpro.com/?cat=&s=%s",
			item: "article.post-item", titleSel: "h2.entry-title a", catSel: "span.meta-cat-dot a", content: "article.post-content"},
		&listDetail{id: "hjzhencai", name: "好家伙影视 hjzhencai.top", home: "https://www.hjzhencai.top/", search: "https://www.hjzhencai.top/index.php/vod/search.html?wd=%s",
			item: ".module-card-item", titleSel: ".module-card-item-title a", catSel: ".module-card-item-class", content: ".module-info-main, .down-wrap"},
		&listDetail{id: "kkv", name: "KKV 资源 kkv.q-23.cn", home: "https://kkv.q-23.cn/", search: "https://kkv.q-23.cn/?s=%s",
			item: "article.post", titleSel: ".entry-header h2.entry-title a", content: ".entry-content"},
		&listDetail{id: "5266ys", name: "5266 影视 5266ys.net", home: "https://www.5266ys.net/", method: http.MethodPost, gb18030: true,
			search: "https://www.5266ys.net/e/search/index.php", form: "show=title%%2Csmalltext&tempid=1&tbname=article&keyboard=%s&submit=",
			item: ".listBox li", titleSel: "h3 a", content: ".contentinfo, .mainleft"},
	}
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

// ---------------- melost.cn: JSON search API ----------------

type melost struct{}

func (melost) ID() string   { return "melost" }
func (melost) Name() string { return "Melost 网盘搜索 melost.cn" }
func (melost) Home() string { return "https://www.melost.cn/" }

func (melost) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 3 && ctx.Err() == nil; page++ {
		body, _ := json.Marshal(map[string]any{"page": page, "q": kw, "user": "", "exact": false, "user_distinct": false, "format": []string{},
			"share_time": "", "share_year": "", "size": 30, "order": "", "type": "", "search_ticket": "", "exclude_user": []string{},
			"adv_params": map[string]any{"wechat_pwd": "", "search_code": "", "platform": "pc", "fp_data": "", "automated": "0"}})
		resp, err := c.Do(ctx, http.MethodPost, "https://www.melost.cn/v1/search/disk", body, map[string]string{
			"Content-Type": "application/json", "Accept": "application/json, text/plain, */*", "Origin": "https://www.melost.cn", "Referer": "https://www.melost.cn/search"})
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
			firstErr = fmt.Errorf("melost: %w", err)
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

// ---------------- yunso.net: search API answering an HTML fragment ----------------

type yunso struct{}

func (yunso) ID() string   { return "yunso" }
func (yunso) Name() string { return "云搜 yunso.net" }
func (yunso) Home() string { return "https://www.yunso.net/" }

func (yunso) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 3 && ctx.Err() == nil; page++ {
		v := url.Values{"requestID": {""}, "mode": {"90002"}, "scope_content": {"0"}, "stype": {""}, "wd": {kw}, "uk": {""},
			"page": {strconv.Itoa(page)}, "limit": {"20"}, "screen_filetype": {""}}
		resp, err := c.Do(ctx, http.MethodPost, "https://www.yunso.net/api/Core/search2?"+v.Encode(), nil, map[string]string{
			"Accept": "application/json, text/plain, */*", "Origin": "https://www.yunso.net", "X-Requested-With": "XMLHttpRequest",
			"Referer": "https://www.yunso.net/index/user/s?wd=" + url.QueryEscape(kw)})
		if err != nil {
			firstErr = err
			break
		}
		var r struct {
			Data string `json:"data"` // "code" is sometimes a number, sometimes a string
		}
		if err := json.Unmarshal(resp.Body, &r); err != nil {
			firstErr = fmt.Errorf("yunso: %w", err)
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

// ---------------- 451024.xyz: JSON media search API ----------------

type meitizy struct{}

func (meitizy) ID() string   { return "meitizy" }
func (meitizy) Name() string { return "媒体资源 video.451024.xyz" }
func (meitizy) Home() string { return "https://video.451024.xyz/" }

func (meitizy) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 4 && ctx.Err() == nil; page++ {
		h, n, err := meitizyPage(ctx, c, kw, page)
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
func meitizyPage(ctx context.Context, c *Client, kw string, page int) ([]Hit, int, error) {
	body, _ := json.Marshal(map[string]any{"title": kw, "page": page, "size": 10})
	resp, err := c.Do(ctx, http.MethodPost, "https://apis.451024.xyz/api/media/search", body, map[string]string{
		"Content-Type": "application/json", "Accept": "application/json, text/plain, */*", "Origin": "https://video.451024.xyz", "Referer": "https://video.451024.xyz/"})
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
		return nil, 0, fmt.Errorf("meitizy: %w", err)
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

// ---------------- xykmovie.com: result list carries the links ----------------

type xykmovie struct{}

func (xykmovie) ID() string   { return "xykmovie" }
func (xykmovie) Name() string { return "小宇搜索 xykmovie.com" }
func (xykmovie) Home() string { return "https://xykmovie.com/" }

var reAnyURL = regexp.MustCompile(`https?://[^\s"'<>]+`)

func (xykmovie) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var hits []Hit
	var firstErr error
	for page := 1; page <= 2 && ctx.Err() == nil; page++ {
		doc, _, err := c.Doc(ctx, fmt.Sprintf("https://xykmovie.com/s/%d/%s", page, url.PathEscape(kw)), "https://xykmovie.com/")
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

// ---------------- 1lou.me: forum search API → thread pages ----------------

type lou1 struct{}

func (lou1) ID() string   { return "1lou" }
func (lou1) Name() string { return "1楼论坛 1lou.me" }
func (lou1) Home() string { return "https://www.1lou.me/" }

func (lou1) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	resp, err := c.Do(ctx, http.MethodGet, "https://www.1lou.me/search/api/search.php?"+url.Values{"q": {kw}}.Encode(), nil,
		map[string]string{"Accept": "application/json, text/plain, */*", "Referer": "https://www.1lou.me/"})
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
		return nil, fmt.Errorf("1lou: %w", err)
	}
	base, _ := url.Parse("https://www.1lou.me/")
	var hits []Hit
	for _, h := range r.Data.Hits {
		t := stripTags(h.Subject)
		u := absURL(base, h.ThreadURL)
		if t == "" || u == "" || !titleMatches(t, kw) {
			continue
		}
		hits = append(hits, Hit{Key: hashKey(u), Title: t, PageURL: u})
	}
	return detailLinks(ctx, c, hits, 12, "div.message[isfirst='1'], .message", "https://www.1lou.me/"), nil
}
