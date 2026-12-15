package linkid

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// Found is a link located in untrusted page text, with any nearby extraction code.
type Found struct {
	Row          int    `json:"-"` // page-local grouping only, never used as an item key
	RowTitle     string `json:"row_title,omitempty"`
	Link         Link   `json:"link"`
	Code         string `json:"code,omitempty"`
	CodeEvidence string `json:"code_evidence,omitempty"` // url_param | nearby_text | anchor_text | title_attr
	Evidence     string `json:"evidence"`                // anchor_href | text_match
	Label        string `json:"label,omitempty"`         // anchor text / nearby label (untrusted, display only)
}

// shareHosts are the netdisk hosts searched for in free text (Parse decides what is a share).
// A leading "*." also matches subdomains.
var shareHosts = []string{
	"pan.baidu.com", "yun.baidu.com", "pan.quark.cn", "pan.xunlei.com", "*.alipan.com", "alipan.com", "*.aliyundrive.com", "aliyundrive.com",
	"drive.uc.cn", "cloud.189.cn", "h5.cloud.189.cn", "*.yun.139.com", "yun.139.com", "*.caiyun.139.com", "caiyun.139.com", "caiyun.feixin.10086.cn",
	"*.123pan.com", "123pan.com", "123pan.cn", "*.123684.com", "123684.com", "*.123685.com", "123685.com", "*.123865.com", "123865.com",
	"*.123912.com", "123912.com", "*.123592.com", "123592.com", "115.com", "*.115.com", "115cdn.com", "*.115cdn.com", "anxia.com", "*.anxia.com",
	"mypikpak.com", "*.mypikpak.com", "guangyapan.com", "*.guangyapan.com", "share.weiyun.com", "jianguoyun.com", "*.jianguoyun.com",
	"*.ctfile.com", "*.545c.com", "545c.com", "*.u062.com", "u062.com", "*.474b.com", "474b.com", "*.306t.com", "306t.com", "*.089u.com", "089u.com",
	"*.z701.com", "z701.com", "*.590m.com", "590m.com", "*.u7e.com", "u7e.com", "*.t00y.com", "t00y.com", "*.707a.com", "707a.com", "2k8.cc",
	"wenshushu.cn", "*.wenshushu.cn", "c.wss.ink", "cowtransfer.com", "*.cowtransfer.com", "feijipan.com", "*.feijipan.com", "feijix.com",
	"feimaoyun.com", "*.feimaoyun.com", "jiemiyun.com", "pan.wo.cn", "1drv.ms", "onedrive.live.com", "drive.google.com", "mega.nz", "mega.co.nz",
	"dropbox.com", "*.dropbox.com", "docs.google.com",
}

// allLinks matches magnet URIs, ed2k file links and URLs on the share hosts (plus Lanzou's
// many mirror domains: lanzou*.com). Built from shareHosts.
var allLinks = func() *regexp.Regexp {
	var hosts []string
	for _, r := range routes {
		hosts = append(hosts, regexp.QuoteMeta(r.host))
	}
	for _, h := range shareHosts {
		q := regexp.QuoteMeta(strings.TrimPrefix(h, "*."))
		if strings.HasPrefix(h, "*.") {
			q = `(?:[\w-]+\.)+` + q
		}
		hosts = append(hosts, q)
	}
	hosts = append(hosts, `(?:[\w-]+\.)?lanzou[a-z]?\.com`)
	host := `(?:www\.)?(?:` + strings.Join(hosts, "|") + `)`
	return regexp.MustCompile(`(?i)` +
		`magnet:\?[^\s'"<>，。]+` +
		`|ed2k://\|file\|[^|\s]+\|[0-9]+\|[0-9a-f]{32}\|(?:[^\s'"<>]*?\|/)?` +
		`|https?://` + host + `(?::[0-9]+)?(?:/[^\s'"<>()（）\[\]，。]*)?(?:（访问码[：:][a-z0-9]+）)?`)
}()

// nearbyCode reads an extraction code (4-6 letters/digits) written after a label such as
// "提取码：" in the text following a link.
var nearbyCode = regexp.MustCompile(`(?i)(?:提取码|访问码|提取密码|密码|pwd|code)\s*[：:=]?\s*([a-z0-9]{4,8})(?:[^a-z0-9]|$)`)

// ExtractText finds share links in plain text and attaches codes found shortly after each link
// (bounded by the next link, so a code is never borrowed from a later link).
func ExtractText(text string) []Found {
	locs := allLinks.FindAllStringIndex(text, -1)
	var out []Found
	seen := map[string]int{}
	for i, loc := range locs {
		raw := text[loc[0]:loc[1]]
		l, err := Parse(raw)
		if err != nil {
			continue
		}
		f := Found{Link: l, Evidence: "text_match"}
		if l.URLCode != "" {
			f.Code, f.CodeEvidence = l.URLCode, "url_param"
		} else if l.Provider != Magnet {
			end := len(text)
			if i+1 < len(locs) {
				end = locs[i+1][0]
			}
			window := text[loc[1]:end]
			if len(window) > 120 {
				window = cutRunes(window, 60)
			}
			if m := nearbyCode.FindStringSubmatch(window); m != nil {
				f.Code, f.CodeEvidence = m[1], "nearby_text"
			}
		}
		key := l.Provider + "|" + l.Identity
		if j, ok := seen[key]; ok {
			if out[j].Code == "" && f.Code != "" {
				out[j].Code, out[j].CodeEvidence = f.Code, f.CodeEvidence
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, f)
	}
	return out
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// ExtractHTML extracts links from anchors under sel and from its visible text.
// Anchor hrefs take precedence; text matches fill in links shown as plain text.
func ExtractHTML(sel *goquery.Selection) []Found {
	return ExtractPage(sel, nil)
}

var listRow = goquery.Single("tr,li,article,.search-item,.result-item,.list-group-item,.resource-item,.download-item,[itemtype$='/ListItem']")
var controls = goquery.Single(linkControl)

const linkControl = "a[href],[data-url],[data-source-url],[data-href],[data-clipboard-text],[data-magnet],[data-link],[data-copy],[data-download-url],[data-file-url],[data-share-url],input[value]"

// ExtractPage also resolves relative file anchors when a trusted page base
// is provided by the crawler. Row identities are shared across all methods.
func ExtractPage(sel *goquery.Selection, base *url.URL) []Found {
	var out []Found
	seen := map[string]int{}
	add := func(f Found) {
		key := f.Link.Provider + "|" + f.Link.Identity
		if j, ok := seen[key]; ok {
			if out[j].Code == "" && f.Code != "" {
				out[j].Code, out[j].CodeEvidence = f.Code, f.CodeEvidence
			}
			return
		}
		seen[key] = len(out)
		out = append(out, f)
	}
	type rowMeta struct {
		id    int
		title string
	}
	rows := make(map[*html.Node]rowMeta)
	rowInfo := func(n *html.Node) (int, string) {
		for ; n != nil; n = n.Parent {
			if info, ok := rows[n]; ok {
				return info.id, info.title
			}
			if n.Type == html.ElementNode && listRow.Match(n) {
				info := rowMeta{len(rows) + 1, rowTitle(goquery.NewDocumentFromNode(n).Selection)}
				rows[n] = info
				return info.id, info.title
			}
		}
		return 0, ""
	}
	sel.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		href := strings.TrimSpace(a.AttrOr("href", ""))
		if strings.HasPrefix(href, "//") {
			href = "https:" + href
		}
		if base != nil && href != "" && !strings.HasPrefix(href, "#") {
			if ref, err := url.Parse(href); err == nil && !ref.IsAbs() {
				href = base.ResolveReference(ref).String()
			}
		}
		l, err := Parse(href)
		if err != nil {
			return
		}
		// A header installer repeated across the site must not suppress a
		// real row lower on the same page with the same file URL.
		if base != nil && l.Provider == Direct && a.Closest("nav,header,footer,aside,[role=navigation],.footer,.header,.navbar,.menu,.sidebar").Length() > 0 {
			return
		}
		f := Found{Link: l, Evidence: "anchor_href", Label: clean(a.Text())}
		f.Row, f.RowTitle = rowInfo(a.Get(0))
		switch {
		case l.URLCode != "":
			f.Code, f.CodeEvidence = l.URLCode, "url_param"
		case l.Provider == Magnet || l.Provider == Direct || l.Provider == ED2K:
		default:
			if m := nearbyCode.FindStringSubmatch(a.AttrOr("title", "")); m != nil {
				f.Code, f.CodeEvidence = m[1], "title_attr"
			} else if m := nearbyCode.FindStringSubmatch(a.Text()); m != nil {
				f.Code, f.CodeEvidence = m[1], "anchor_text"
			} else {
				// Stop at the next link, even when adjacent anchors have the same label.
				var after strings.Builder
				for n := a.Get(0).NextSibling; n != nil && after.Len() < 120; n = n.NextSibling {
					part := goquery.NewDocumentFromNode(n).Selection
					if part.Is(linkControl) || part.Find(linkControl).Length() > 0 || allLinks.MatchString(part.Text()) {
						break
					}
					after.WriteString(part.Text())
				}
				if m := nearbyCode.FindStringSubmatch(cutRunes(after.String(), 40)); m != nil {
					f.Code, f.CodeEvidence = m[1], "nearby_text"
				}
			}
		}
		add(f)
	})
	// Links carried in data attributes of buttons (e.g. data-source-url + data-source-password).
	sel.Find("[data-source-url],[data-url],[data-href],[data-clipboard-text],[data-magnet],[data-link],[data-copy],[data-download-url],[data-file-url],[data-share-url],input[value]").Each(func(_ int, s *goquery.Selection) {
		for _, attr := range []string{"data-source-url", "data-url", "data-href", "data-clipboard-text", "data-magnet", "data-link", "data-copy", "data-download-url", "data-file-url", "data-share-url", "value"} {
			v := strings.TrimSpace(s.AttrOr(attr, ""))
			if strings.HasPrefix(v, "//") {
				v = "https:" + v
			}
			if v == "" {
				continue
			}
			// Copy buttons may carry a whole sharing message, not just a URL.
			if (attr == "data-clipboard-text" || attr == "data-copy") && strings.ContainsAny(v, " \n\t　") {
				parts := ExtractText(v)
				for _, part := range parts {
					part.Row, part.RowTitle = rowInfo(s.Get(0))
					part.Evidence, part.Label = "data_attr", clean(s.Text())
					add(part)
				}
				if len(parts) > 0 {
					continue
				}
			}
			if base != nil && (attr == "data-download-url" || attr == "data-file-url" || attr == "data-href" || attr == "data-url") && !strings.HasPrefix(v, "#") {
				if ref, err := url.Parse(v); err == nil && !ref.IsAbs() {
					v = base.ResolveReference(ref).String()
				}
			}
			l, err := Parse(v)
			if err != nil {
				continue
			}
			f := Found{Link: l, Evidence: "data_attr", Label: clean(s.Text())}
			f.Row, f.RowTitle = rowInfo(s.Get(0))
			if l.URLCode != "" {
				f.Code, f.CodeEvidence = l.URLCode, "url_param"
			} else {
				for _, pa := range []string{"data-source-password", "data-password", "data-code"} {
					if c := strings.TrimSpace(s.AttrOr(pa, "")); reCode4to8.MatchString(c) {
						f.Code, f.CodeEvidence = c, "data_attr"
						break
					}
				}
			}
			add(f)
		}
	})
	// A plain-text URL on a list page needs its own row's heading. Flush at
	// row and control boundaries so a following item cannot lend it a code.
	var visible strings.Builder
	var owner *html.Node
	flush := func() {
		if visible.Len() == 0 {
			return
		}
		for _, f := range ExtractText(visible.String()) {
			f.Row, f.RowTitle = rowInfo(owner)
			add(f)
		}
		visible.Reset()
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript" || n.Data == "template") {
			return
		}
		boundary := n.Type == html.ElementNode && (listRow.Match(n) || controls.Match(n))
		if boundary {
			flush()
		}
		if n.Type == html.TextNode {
			owner = n.Parent
			visible.WriteString(n.Data)
			visible.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
		if boundary {
			flush()
		}
	}
	for _, n := range sel.Nodes {
		visit(n)
		flush()
	}
	return out
}

func clean(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.Join(strings.Fields(s), " ")
	return cutRunes(s, 200)
}

// Only associate headings within the closest row, never the entire listing.
func rowTitle(row *goquery.Selection) string {
	heading := row.Find("h1,h2,h3,h4,.title,.entry-title,.name,.subject,[itemprop=name],a[href*='/view/']:not([href*='#'])").First()
	if heading.Length() > 0 {
		return clean(heading.Text())
	}
	if row.Is("tr") {
		cell := row.ChildrenFiltered("td").First()
		if cell.Find("a[href^='magnet:']").Length() == 0 {
			return clean(cell.Text())
		}
	}
	return ""
}
