package crawler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// The journal's publication language is independent of the language of
// its metadata. Restrict this feed to single-language journals with a DOI.
const doajFeed = "https://doaj.org/api/search/articles/bibjson.journal.language:ZH%20AND%20NOT%20bibjson.journal.language:EN%20AND%20bibjson.identifier.type:doi?pageSize=50&page="
const ntuCourses = "https://ocw.aca.ntu.edu.tw/courses"
const nthuCourses = "https://ocw.nthu.edu.tw/courses?type=&search=&classid=0&order=time&maximum=30&year=&p="
const statsYearbooks = "https://www.stats.gov.cn/sj/ndsj/"
const statsBulletins = "https://www.stats.gov.cn/sj/tjgb/ndtjgb/"
const whitePapers = "https://www.gov.cn/zhengce/baipishu/"
const standards = "https://www.w3.org/TR/"
const jmlrBase = "https://www.jmlr.org/papers/v"

func addOpenCollections(m map[string]func(*catalogue, []byte) error) {
	// DOAJ search returns HTTP 400 past record 1000, even when the
	// response advertises more matches. Each feed page requests 50.
	const doajPages = 1000 / 50
	for i := 1; i <= doajPages; i++ {
		m[doajFeed+strconv.Itoa(i)] = (*catalogue).openJournal
	}
	m["https://ziglang.org/download/index.json"] = (*catalogue).zigDownloads
	for i := 1; i <= 13; i++ {
		m[ntuCourses+"?page="+strconv.Itoa(i)] = collectionPage(ntuCourses, "ntuocw", "臺大開放式課程", "course")
	}
	for i := 1; i <= 8; i++ {
		m[nthuCourses+strconv.Itoa(i)] = collectionPage(nthuCourses, "nthuocw", "清華開放式課程", "course")
	}
	for v := 12; v <= 27; v++ {
		raw := jmlrBase + strconv.Itoa(v) + "/"
		m[raw] = collectionPage(raw, "jmlr", "JMLR", "paper")
	}
	m[statsYearbooks] = collectionPage(statsYearbooks, "statscn", "中国统计年鉴", "document")
	m[statsBulletins] = collectionPage(statsBulletins, "statscn", "国民经济和社会发展统计公报", "document")
	m[whitePapers] = collectionPage(whitePapers, "whitepaper", "中国政府白皮书", "document")
	m[standards] = collectionPage(standards, "w3c", "W3C", "document")
	m["https://rawtherapee.com/"] = (*catalogue).rawTherapee
	manuals := map[string]string{
		"https://www.mot.gov.cn/shuju/":                      "交通运输部",
		"https://www.mot.gov.cn/shuju/tongjishuju/":          "交通运输部",
		"https://www.nsfc.gov.cn/":                           "国家自然科学基金委员会",
		"https://zh.d2l.ai/":                                 "动手学深度学习",
		"https://www.debian.org/doc/user-manuals.zh-cn.html": "Debian",
		"https://docs.gimp.org/":                             "GIMP",
		"https://www.postgresql.org/docs/":                   "PostgreSQL",
		"https://www.chnmuseum.cn/shxg/zlxz/":                "中国国家博物馆",
	}
	for _, tool := range []string{"bash", "make", "coreutils", "grep", "sed"} {
		manuals["https://www.gnu.org/software/"+tool+"/manual/"] = "GNU " + tool
	}
	for year := 2016; year <= 2025; year++ {
		for _, edition := range []string{"sc", "tc"} {
			manuals[fmt.Sprintf("https://www.yearbook.gov.hk/%d/%s/", year, edition)] = fmt.Sprintf("香港年报 %d", year)
		}
	}
	for raw, label := range manuals {
		m[raw] = collectionPage(raw, linkid.Direct, label, "document")
	}
}

var doajID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (l *catalogue) openJournal(body []byte) error {
	var j struct {
		Total   *int
		Results []struct {
			ID  string
			Bib struct {
				Title, Year string
				Journal     struct {
					Title    string
					Language []string
				}
				Identifier []struct{ ID, Type string }
				Link       []struct{ URL, Type string }
			} `json:"bibjson"`
		}
	}
	if err := json.Unmarshal(body, &j); err != nil {
		return err
	}
	if j.Total == nil || j.Results == nil {
		return fmt.Errorf("missing DOAJ search result")
	}
	l.validEmpty = true
	for _, r := range j.Results {
		b := r.Bib
		if !doajID.MatchString(r.ID) || !slices.Equal(b.Journal.Language, []string{"ZH"}) || len(b.Title) > 1800 || len(b.Journal.Title) > 500 || strings.ContainsRune(b.Title+b.Journal.Title+b.Year, 0) {
			continue
		}
		full := false
		for _, h := range b.Link {
			u, err := url.Parse(h.URL)
			if h.Type == "fulltext" && err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") {
				full = true
				break
			}
		}
		if !full {
			continue
		}
		// Link through the persistent DOI resolver, never request a feed-supplied URL.
		for _, id := range b.Identifier {
			if id.Type != "doi" {
				continue
			}
			target := "https://doi.org/" + strings.ToLower(strings.TrimSpace(id.ID))
			if p, err := linkid.Parse(target); err != nil || p.Provider != "doi" {
				continue
			}
			before := len(l.items)
			l.localized("https://doaj.org/api/articles/"+r.ID, target, html.UnescapeString(b.Title), "DOAJ · "+b.Journal.Title+" "+b.Year, "paper", "")
			if len(l.items) > before {
				// The feed specifies a journal language, not the article's text.
				m := &l.items[before].Meta
				m.Languages = append(m.Languages, ingest.LanguageEvidence{Aspect: "journal", Language: "zh", Source: "journal_language", Confidence: 60})
			}
			break
		}
	}
	return nil
}

var courseClick = regexp.MustCompile(`^window[.]open\('(https://ocw[.]nthu[.]edu[.]tw/courses/[1-9][0-9]{0,4})'\);?$`)
var manualLang = regexp.MustCompile(`[.-]([a-z]{2})(?:[-_][A-Za-z]{2})?[.]pdf$`)
var yearLabel = regexp.MustCompile(`^20[0-9]{2}年$`)

// Read only links on the designated collection page. No JS execution,
// external mirrors, search URLs or guessed chapter links.
func collectionPage(raw, provider, label, kind string) func(*catalogue, []byte) error {
	base, _ := url.Parse(raw)
	return func(l *catalogue, body []byte) error {
		doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
		if err != nil {
			return err
		}
		if policy := pageIndexPolicy(doc, nil); noIndex(policy) || strings.Contains(policy, "nofollow") {
			l.validEmpty = true
			return nil
		}
		selector := "a[href]"
		if provider == "nthuocw" {
			selector = ".filtr-item[onclick]"
		}
		doc.Find(selector).Each(func(_ int, a *goquery.Selection) {
			if strings.Contains(strings.ToLower(a.AttrOr("rel", "")), "nofollow") {
				return
			}
			href := a.AttrOr("href", "")
			if provider == "nthuocw" {
				parts := courseClick.FindStringSubmatch(a.AttrOr("onclick", ""))
				if parts == nil {
					return
				}
				href = parts[1]
			}
			u, e := base.Parse(href)
			if e != nil || u.Scheme != "https" || u.Host != base.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
				return
			}
			uri := u.String()
			if provider == linkid.Direct && !linkid.PublisherPDF(uri) {
				return
			}
			link, e := linkid.Parse(uri)
			if e != nil || link.Provider != provider {
				return
			}
			text := strings.Join(strings.Fields(a.Text()), " ")
			lang, source, itemKind := "", uri, kind
			switch provider {
			case "ntuocw", "nthuocw":
				text = strings.TrimSpace(a.Find(".course-card__title,h3").First().Text())
				if strings.Contains(text, "課程預告") {
					return
				}
				if strings.ContainsFunc(text, func(c rune) bool { return unicode.Is(unicode.Han, c) }) {
					lang = "zh"
				}
			case "jmlr":
				if !strings.HasPrefix(uri, raw) {
					return
				}
				dd := a.Closest("dd")
				text = dd.PrevFiltered("dt").Text()
				vol, id, _ := strings.Cut(link.ShareID, "/")
				pdf := "/papers/volume" + vol[1:] + "/" + id + "/" + id + ".pdf"
				if dd.Find("a[href='"+pdf+"']").Length() == 0 {
					return
				}
				lang = "en"
			case "statscn":
				if !yearLabel.MatchString(text) || raw == statsYearbooks && (!strings.HasPrefix(uri, statsYearbooks) || !strings.Contains(uri, text[:4])) || raw == statsBulletins && !strings.Contains(uri, "/sj/zxfb/") {
					return
				}
				lang = "zh"
			case "whitepaper":
				lang = "zh"
			case "w3c":
				lang = "en"
			case linkid.Direct:
				source = raw
				switch base.Host {
				case "www.mot.gov.cn":
					if !strings.Contains(text, "统计") && !strings.Contains(text, "运价指数") && !strings.Contains(text, "公报") {
						return
					}
					lang = "zh"
				case "www.nsfc.gov.cn":
					if !strings.Contains(text, "年度申请规定") {
						return
					}
					lang = "zh"
				case "www.chnmuseum.cn":
					if !strings.Contains(text, "报告") {
						return
					}
					lang = "zh"
				case "www.yearbook.gov.hk":
					lang = "zh"
				case "zh.d2l.ai":
					lang, itemKind = "zh", "book"
				case "www.debian.org", "docs.gimp.org":
					text = path.Base(u.Path)
					if m := manualLang.FindStringSubmatch(text); m != nil {
						lang = m[1]
					}
				default:
					text, lang = path.Base(u.Path), "en"
				}
			}
			if strings.TrimSpace(text) == "" || len(text) > 1600 || strings.ContainsRune(text, 0) {
				return
			}
			l.localized(source, uri, label+" · "+text, label, itemKind, lang)
		})
		return nil
	}
}

var rawTherapeeFile = regexp.MustCompile(`^https://rawtherapee[.]com/shared/builds/mac/RawTherapee_MacOS_[0-9.]+_Universal_([0-9]+(?:[.][0-9]+){1,2})[.]zip$`)

func (l *catalogue) rawTherapee(body []byte) error {
	const page = "https://rawtherapee.com/"
	base, _ := url.Parse(page)
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	if policy := pageIndexPolicy(doc, nil); noIndex(policy) || strings.Contains(policy, "nofollow") {
		l.validEmpty = true
		return nil
	}
	doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		if strings.Contains(strings.ToLower(a.AttrOr("rel", "")), "nofollow") {
			return
		}
		target, e := base.Parse(a.AttrOr("href", ""))
		if e != nil {
			return
		}
		if matches := rawTherapeeFile.FindStringSubmatch(target.String()); matches != nil {
			l.add(page, target.String(), "RawTherapee "+matches[1]+" · macOS", "RawTherapee", "software")
		}
	})
	return nil
}

var zigStable = regexp.MustCompile(`^([0-9]{1,2})[.]([0-9]{1,2})[.]([0-9]{1,2})$`)
var zigFile = regexp.MustCompile(`^zig-[a-z0-9_.-]+[.](?:tar[.]xz|zip)$`)

func (l *catalogue) zigDownloads(body []byte) error {
	var releases map[string]map[string]json.RawMessage
	if err := json.Unmarshal(body, &releases); err != nil {
		return err
	}
	var version string
	best := -1
	for v := range releases {
		parts := zigStable.FindStringSubmatch(v)
		if parts == nil {
			continue
		}
		score := 0
		for _, p := range parts[1:] {
			n, _ := strconv.Atoi(p)
			score = 100*score + n
		}
		if score > best {
			version, best = v, score
		}
	}
	for _, platform := range []string{"x86_64-linux", "aarch64-linux", "x86_64-windows", "x86_64-macos", "aarch64-macos"} {
		var item struct{ Tarball string }
		if json.Unmarshal(releases[version][platform], &item) != nil {
			continue
		}
		name, ok := strings.CutPrefix(item.Tarball, "https://ziglang.org/download/"+version+"/")
		if ok && zigFile.MatchString(name) && strings.Contains(name, platform) && strings.Contains(name, version) {
			l.add("https://ziglang.org/download/index.json", item.Tarball, "Zig "+version+" · "+platform, "Zig", "software")
		}
	}
	return nil
}
