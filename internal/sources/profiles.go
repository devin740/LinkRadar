package sources

// Operator-supplied profiles: latest/category list pages, pagination for history backfill, and
// the detail-page region (and character set) where each site puts its share links.

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/devin740/LinkRadar/internal/linkid"
)

var reDatedlistDetail = regexp.MustCompile(`^/([a-z0-9]+)/(20[0-9]{6})/([0-9]+)\.htm$`)

var datedlistSections = map[string]string{
	"ys": "电影", "gp": "电影", "dsj": "电视剧", "dsj1": "电视剧", "zy": "综艺", "dmq": "动漫",
	"jilupian": "纪录片", "bd": "电影", "1080p": "电影", "4K": "电影", "3d": "电影", "gy": "电影", "dyzt": "电影",
}

func siteTemplate(id, raw string) (*SiteProfile, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false
	}
	base := u.Scheme + "://" + u.Host
	host := u.Hostname()
	switch id {
	case "datedlist":
		return &SiteProfile{
			ID:      "datedlist",
			Name:    host,
			BaseURL: base,
			Hosts:   []string{host},
			Caps:    []string{CapLatest, CapCategory, CapBackfill, CapDetail},
			LatestURLs: []string{
				base + "/",
			},
			BackfillEntries: []string{base + "/dsj/", base + "/ys/", base + "/zy/", base + "/dmq/"},
			PageURL: func(entry string, n int) string {
				if n <= 1 {
					return entry
				}
				return fmt.Sprintf("%sindex_%d.htm", entry, n)
			},
			ParseList: func(doc *goquery.Document, pageURL string) []ListItem {
				var out []ListItem
				seen := map[string]bool{}
				doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
					href := absURL(pageURL, a.AttrOr("href", ""))
					path := strings.TrimPrefix(href, base)
					m := reDatedlistDetail.FindStringSubmatch(path)
					if m == nil || seen[m[3]] {
						return
					}
					title := cleanText(a.Text())
					if title == "" {
						title = cleanText(a.AttrOr("title", ""))
					}
					if title == "" {
						return
					}
					seen[m[3]] = true
					out = append(out, ListItem{Key: m[3], URL: href, Title: title, Category: datedlistSections[m[1]],
						PublishedAt: parseDate(m[2][:4] + "-" + m[2][4:6] + "-" + m[2][6:])})
				})
				return out
			},
			ParseDetail: func(doc *goquery.Document, pageURL string) Detail {
				title := cleanText(doc.Find("title").First().Text())
				if i := strings.Index(title, "_"); i > 0 {
					title = title[:i]
				}
				content := doc.Find("#dede_content").First()
				if content.Length() == 0 {
					content = doc.Find("body")
				}
				d := Detail{Title: title, Description: textOf(content, 800), Links: linkid.ExtractHTML(content)}
				d.PublishedAt = parseDate(doc.Text())
				if m := reDatedlistDetail.FindStringSubmatch(strings.TrimPrefix(pageURL, base)); m != nil {
					d.Category = datedlistSections[m[1]]
				}
				if img, ok := content.Find("img").First().Attr("src"); ok {
					d.Cover = absURL(pageURL, img)
				}
				return d
			},
			DefaultHint: "影视",
		}, true

	case "categorylist":
		categorylistSections := map[string]string{"dianshiju": "电视剧", "dianying": "电影", "ZongYi": "综艺", "donghuapian": "动漫",
			"jilupian": "纪录片", "xijupian": "电影", "dongzuopian": "电影", "aiqingpian": "电影", "kehuanpian": "电影",
			"kongbupian": "电影", "juqingpian": "电影", "zhanzhengpian": "电影", "duanju": "短剧"}
		reCategorylist := regexp.MustCompile("^" + regexp.QuoteMeta(base) + `/((?:[A-Za-z]+/)+)([0-9]+)\.html$`)
		return &SiteProfile{
			ID:      "categorylist",
			Name:    host,
			BaseURL: base,
			Hosts:   []string{host},
			Caps:    []string{CapLatest, CapCategory, CapBackfill, CapDetail},
			LatestURLs: []string{
				base + "/",
				base + "/dianshiju/guoju/",
				base + "/dianshiju/duanju/",
			},
			BackfillEntries: []string{base + "/dianshiju/guoju/", base + "/dianshiju/oumeiju/", base + "/ZongYi/"},
			PageURL: func(entry string, n int) string {
				if n <= 1 {
					return entry
				}
				return fmt.Sprintf("%sindex_%d.html", entry, n)
			},
			ParseList: func(doc *goquery.Document, pageURL string) []ListItem {
				var out []ListItem
				seen := map[string]bool{}
				doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
					href := absURL(pageURL, a.AttrOr("href", ""))
					m := reCategorylist.FindStringSubmatch(href)
					if m == nil || seen[m[2]] {
						return
					}
					title := cleanText(a.AttrOr("title", ""))
					if title == "" {
						title = cleanText(a.Text())
					}
					if title == "" {
						return
					}
					seen[m[2]] = true
					segs := strings.Split(strings.Trim(m[1], "/"), "/")
					cat := ""
					for i := len(segs) - 1; i >= 0 && cat == ""; i-- {
						cat = categorylistSections[segs[i]]
					}
					out = append(out, ListItem{Key: m[2], URL: href, Title: title, Category: cat})
				})
				return out
			},
			ParseDetail: func(doc *goquery.Document, pageURL string) Detail {
				title := ""
				doc.Find("h1").Each(func(_ int, h *goquery.Selection) {
					t := cleanText(h.Text())
					if t != "" && !strings.Contains(t, "6v电影") {
						title = t
					}
				})
				content := doc.Find("#post_content").First()
				if content.Length() == 0 {
					content = doc.Find("body")
				}
				d := Detail{Title: title, Description: textOf(content, 800), Links: linkid.ExtractHTML(content)}
				d.PublishedAt = parseDate(doc.Find(".article_info, .info_date, .date").Text())
				if m := reCategorylist.FindStringSubmatch(pageURL); m != nil {
					segs := strings.Split(strings.Trim(m[1], "/"), "/")
					for i := len(segs) - 1; i >= 0 && d.Category == ""; i-- {
						d.Category = categorylistSections[segs[i]]
					}
				}
				if img, ok := content.Find("img").First().Attr("src"); ok {
					d.Cover = absURL(pageURL, img)
				}
				return d
			},
			DefaultHint: "影视",
		}, true

	case "inlineepisodes":
		// The /new/ list shows title, detail id and the share link inline, grouped under date headers.
		reInlineepisodesID := regexp.MustCompile(`[?&]id=([0-9]+)`)
		return &SiteProfile{
			ID:              "inlineepisodes",
			Name:            host,
			BaseURL:         base,
			Hosts:           []string{host},
			Caps:            []string{CapLatest, CapBackfill},
			LatestURLs:      []string{base + "/new/"},
			BackfillEntries: []string{base + "/new/"},
			PageURL: func(entry string, n int) string {
				if n <= 1 {
					return entry
				}
				return fmt.Sprintf("%s?page=%d", entry, n)
			},
			ParseList: func(doc *goquery.Document, pageURL string) []ListItem {
				var out []ListItem
				seen := map[string]bool{}
				doc.Find("tr").Each(func(_ int, tr *goquery.Selection) {
					var item ListItem
					tr.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
						href := a.AttrOr("href", "")
						if m := reInlineepisodesID.FindStringSubmatch(href); m != nil && item.Key == "" {
							item.Key = m[1]
							item.URL = absURL(pageURL, href)
							item.Title = cleanText(a.Text())
						}
					})
					if item.Key == "" || seen[item.Key] {
						return
					}
					item.InlineLinks = linkid.ExtractHTML(tr)
					if len(item.InlineLinks) == 0 {
						return
					}
					// nearest preceding date header
					if hdr := tr.Closest("table").PrevAllFiltered(".date-header").First(); hdr.Length() > 0 {
						item.PublishedAt = parseDate(hdr.Text())
					}
					item.Category = "短剧"
					seen[item.Key] = true
					out = append(out, item)
				})
				return out
			},
			ParseDetail: func(doc *goquery.Document, pageURL string) Detail {
				return Detail{Title: cleanText(doc.Find("title").First().Text()), Links: linkid.ExtractHTML(doc.Find("body"))}
			},
			DefaultHint: "短剧",
		}, true
	}
	return rowTemplate(id, base)
}
