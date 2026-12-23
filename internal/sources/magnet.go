package sources

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// The scheduled listings and keyword searches use the same row parsers.
func rowTemplate(id, base string) (*SiteProfile, bool) {
	for _, p := range []*SiteProfile{
		{ID: "hashdetail", Name: base, BaseURL: base, LatestURLs: []string{base + "/listing"}, ParseList: HashdetailList, ParseDetail: HashdetailDetail},
		{ID: "sizelist", Name: base, BaseURL: base, ParseList: tokyoList, PageURL: func(entry string, n int) string { return fmt.Sprintf("%s?page=%d&cat=0", entry, n-1) }},
		{ID: "releaselist", Name: base, BaseURL: base, ParseList: animeList, DefaultHint: "动漫"},
		{ID: "calendarlist", Name: base, BaseURL: base, ParseList: calendarlistList},
	} {
		u, _ := url.Parse(p.BaseURL)
		p.Hosts = []string{u.Hostname()}
		if len(p.LatestURLs) == 0 {
			p.LatestURLs = []string{p.BaseURL + "/"}
		}
		p.Caps = []string{CapLatest}
		if p.ParseDetail != nil {
			p.Caps = append(p.Caps, CapDetail)
		}
		// CALENDARLIST allows the front page but disallows list pagination.
		if p.ID != "calendarlist" {
			p.Caps = append(p.Caps, CapBackfill)
			p.CatchUp = true
			p.BackfillEntries = p.LatestURLs
			if p.PageURL == nil {
				p.PageURL = func(entry string, n int) string { return fmt.Sprintf("%s?page=%d", entry, n) }
			}
		}
		if id == p.ID {
			return p, true
		}
	}
	return nil, false
}

var hashdetailID = regexp.MustCompile("^/![A-Za-z0-9_-]{2,32}$")

func HashdetailList(doc *goquery.Document, pageURL string) []ListItem {
	var out []ListItem
	seen := map[string]bool{}
	doc.Find("table.file-list tbody a[href], td.result-title a[href]").Each(func(_ int, a *goquery.Selection) {
		href := a.AttrOr("href", "")
		title := cleanText(a.Text())
		if !hashdetailID.MatchString(href) || seen[href] || title == "" {
			return
		}
		seen[href] = true
		out = append(out, ListItem{Key: href, URL: absURL(pageURL, href), Title: title})
	})
	return out
}

func HashdetailDetail(doc *goquery.Document, _ string) Detail {
	d := Detail{Title: cleanText(doc.Find(".magnet-title, h1").First().Text())}
	// Stay within the work's own box. Related releases are separate items.
	box := doc.Find(".magnet-box").First()
	if box.Length() == 0 {
		// A page with only recommendations has no primary magnet.
		box = doc.Find("main,article").First()
		if box.Find("input[value^='magnet:'],a[href^='magnet:'],[data-magnet]").Length() != 1 {
			return d
		}
	}
	for _, f := range linkid.ExtractHTML(box) {
		if f.Link.Provider == linkid.Magnet {
			d.Links = []linkid.Found{f}
			break
		}
	}
	doc.Find("dl.torrent-info dt").Each(func(_ int, dt *goquery.Selection) {
		value := cleanText(dt.NextFiltered("dd").Text())
		switch strings.Trim(cleanText(dt.Text()), " :：") {
		case "大小":
			d.Meta.Size = parseHumanSize(value)
		case "发布日期":
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", value, cst); err == nil {
				d.PublishedAt = &t
			} else {
				d.PublishedAt = parseDate(value)
			}
		}
	})
	if doc.Find(".torrent-info a[href*='javtxt.'], .torrent-info a[data-random-domain^='javtxt.']").Length() > 0 {
		d.Category = "成人"
		d.Meta.UpstreamType = "xxx"
	}
	doc.Find("table.file-list").First().Find("tbody tr").Each(func(_ int, tr *goquery.Selection) {
		cols := tr.ChildrenFiltered("td")
		name := cleanText(cols.First().Text())
		if cols.Length() < 2 || name == "" || cols.First().Find("a").Length() > 0 {
			return
		}
		d.Meta.FilesCount++
		if len(d.Meta.Files) < 100 {
			d.Meta.Files = append(d.Meta.Files, classify.File{Path: cutPath(name), Size: parseHumanSize(cols.Last().Text())})
		}
	})
	switch {
	case d.Meta.FilesCount > 100:
		d.Meta.FilesStatus = "over_threshold"
	case d.Meta.FilesCount > 1:
		d.Meta.FilesStatus = "multi"
	case d.Meta.FilesCount == 1:
		d.Meta.FilesStatus = "single"
	}
	return d
}

func cutPath(name string) string {
	r := []rune(name)
	if len(r) > 350 {
		return string(r[len(r)-350:])
	}
	return name
}

// One validated hash per item. Never merge a table of magnets into one work.
func magnetItem(row *goquery.Selection, title, page, category string) (ListItem, bool) {
	raw := row.Find("a[href^='magnet:']").First().AttrOr("href", "")
	if raw == "" {
		raw = row.Find("[data-magnet]").First().AttrOr("data-magnet", "")
	}
	l, err := linkid.Parse(raw)
	if err != nil || l.Magnet == nil {
		return ListItem{}, false
	}
	title = firstNonEmpty(cleanText(title), l.Magnet.DisplayName)
	if title == "" {
		return ListItem{}, false
	}
	item := ListItem{Key: l.Identity, URL: page, Title: title, Category: category, InlineLinks: []linkid.Found{{Link: l, Evidence: "magnet_row", Label: title}}}
	if category == "成人" {
		item.Meta.UpstreamType = "xxx"
	}
	return item, true
}

var tokyoSize = regexp.MustCompile("Size: *([0-9.]+ *[A-Za-z]+)")

func tokyoList(doc *goquery.Document, pageURL string) []ListItem {
	var items []ListItem
	labels := map[string]string{"1": "动漫", "2": "音乐", "3": "漫画", "4": "成人", "8": "电视剧", "9": "音乐", "12": "成人", "13": "成人", "14": "成人", "15": "成人"}
	doc.Find("table.listing td.desc-top").Each(func(_ int, td *goquery.Selection) {
		row := td.Parent()
		cat := strings.TrimPrefix(row.Find("a[href^='?cat=']").First().AttrOr("href", ""), "?cat=")
		detail := row.Find("a[href^='details.php?id=']").AttrOr("href", "")
		title := td.Find("a:not([href^='magnet:'])").First().Text()
		it, ok := magnetItem(row, title, absURL(pageURL, detail), labels[cat])
		if !ok {
			return
		}
		if m := tokyoSize.FindStringSubmatch(row.Next().Find(".desc-bot").Text()); m != nil {
			it.Meta.Size = parseHumanSize(m[1])
		}
		items = append(items, it)
	})
	return items
}

func animeList(doc *goquery.Document, pageURL string) []ListItem {
	var items []ListItem
	doc.Find(".home_list_entry").Each(func(_ int, row *goquery.Selection) {
		a := row.Find(".link a").First()
		it, ok := magnetItem(row, a.Text(), absURL(pageURL, a.AttrOr("href", "")), "动漫")
		if !ok {
			return
		}
		it.Meta.Size = parseHumanSize(row.Find(".size").First().Text())
		items = append(items, it)
	})
	return items
}

func calendarlistList(doc *goquery.Document, pageURL string) []ListItem {
	var items []ListItem
	labels := map[string]string{"動畫": "动漫", "動漫": "动漫", "漫畫": "漫画", "音樂": "音乐", "遊戲": "游戏", "日劇": "电视剧", "特攝": "电视剧"}
	doc.Find("td.title a[href^='/topics/view/']").Each(func(_ int, a *goquery.Selection) {
		row := a.Closest("tr")
		cols := row.ChildrenFiltered("td")
		it, ok := magnetItem(row, a.Text(), absURL(pageURL, a.AttrOr("href", "")), labels[cleanText(cols.Eq(1).Text())])
		if !ok {
			return
		}
		it.Meta.Size = parseHumanSize(cols.Eq(4).Text())
		items = append(items, it)
	})
	return items
}

// HashrowsList also serves keyword searches, without downloading any .torrent file.
func HashrowsList(doc *goquery.Document, pageURL string) []ListItem {
	var items []ListItem
	labels := map[string]string{"Anime": "动漫", "Audio": "音乐", "Literature": "书籍", "Software": "软件"}
	doc.Find("table.torrent-list tbody tr").Each(func(_ int, row *goquery.Selection) {
		a := row.Find("a[href^='/view/']:not([href*='#'])").First()
		cat, _, _ := strings.Cut(row.Find("img.category-icon").AttrOr("alt", ""), " - ")
		it, ok := magnetItem(row, a.Text(), absURL(pageURL, a.AttrOr("href", "")), labels[cat])
		if !ok {
			return
		}
		it.Meta.Size = parseHumanSize(row.ChildrenFiltered("td").Eq(3).Text())
		if n, err := strconv.ParseInt(row.Find("[data-timestamp]").AttrOr("data-timestamp", ""), 10, 64); err == nil && n > 0 && n < 4102444800 {
			t := time.Unix(n, 0).UTC()
			it.PublishedAt = &t
		}
		items = append(items, it)
	})
	return items
}
