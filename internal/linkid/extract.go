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
	AudioWork         string   `json:"-"`
	ResourceLanguages []string `json:"-"` // explicit language of this distribution only
	Row               int      `json:"-"` // page-local grouping only, never used as an item key
	RowTitle          string   `json:"row_title,omitempty"`
	Link              Link     `json:"link"`
	Code              string   `json:"code,omitempty"`
	CodeEvidence      string   `json:"code_evidence,omitempty"` // url_param | nearby_text | anchor_text | title_attr
	Evidence          string   `json:"evidence"`                // anchor_href | text_match
	Label             string   `json:"label,omitempty"`         // anchor text / nearby label (untrusted, display only)
}

// Find candidates independently of the site's language. Parse is the
// single authority for supported share routes and file extensions.
var allLinks = regexp.MustCompile(`(?i)magnet:\?[^\s'"<>，。]+` +
	`|ed2k://\|file\|[^|\r\n<>]{1,500}\|[0-9]+\|[0-9a-f]{32}\|(?:[^\s'"<>]*?\|/)?` +
	`|ed2k://%7cfile%7c[^\r\n<>]{1,500}?%7c[0-9]+%7c[0-9a-f]{32}%7c/?` +
	`|(?:magnet(?:%3a|:)%3f|ed2k(?:%3a|:)%2f%2f)[^\s'"<>，。]+` +
	`|https?://[^\s'"<>()（）\[\]，。、؛،]+(?:（访问码[：:][a-z0-9]+）)?`)

// Only unwrap a complete encoded P2P URI once. Do not decode query values
// such as a magnet's display name or tracker URL a second time.
func unwrapP2P(v string) string {
	prefix := strings.ToLower(v[:min(len(v), 16)])
	if strings.HasPrefix(prefix, "magnet:%3f") || strings.HasPrefix(prefix, "ed2k:%2f%2f") || strings.HasPrefix(prefix, "magnet%3a%3f") || strings.HasPrefix(prefix, "ed2k%3a%2f%2f") {
		if raw, err := url.PathUnescape(v); err == nil && !strings.ContainsAny(raw, "\x00\r\n") {
			return raw
		}
	}
	if strings.HasPrefix(prefix, "ed2k://%7c") {
		return strings.ReplaceAll(strings.ReplaceAll(v, "%7c", "|"), "%7C", "|")
	}
	return v
}

// nearbyCode reads an extraction code (4-6 letters/digits) written after a label such as
// "提取码：" in the text following a link.
var nearbyCode = regexp.MustCompile(`(?i)(?:提取码|访问码|提取密码|密码|pwd|code|password|passwort|contraseña|senha|mot de passe|пароль|パスワード|비밀번호|كلمة المرور)\s*[：:=]?\s*([a-z0-9]{4,8})(?:[^a-z0-9]|$)`)

// ExtractText finds share links in plain text and attaches codes found shortly after each link
// (bounded by the next link, so a code is never borrowed from a later link).
func ExtractText(text string) []Found {
	locs := allLinks.FindAllStringIndex(text, -1)
	var out []Found
	seen := map[string]int{}
	for i, loc := range locs {
		raw := unwrapP2P(text[loc[0]:loc[1]])
		l, err := Parse(raw)
		if err != nil {
			continue
		}
		f := Found{Link: l, Evidence: "text_match"}
		if l.URLCode != "" {
			f.Code, f.CodeEvidence = l.URLCode, "url_param"
		} else if l.Provider != Magnet && l.Provider != Direct && l.Provider != ED2K {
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

var listRow = goquery.Single("tr,li,article,[role=listitem],[role=row],[itemscope][itemtype$='/Dataset'],[itemscope][itemtype$='/SoftwareApplication'],.publication-item,.paper-item,.search-item,.result-item,.list-group-item,.resource-item,.download-item,[itemtype$='/ListItem']")
var documentFormat = regexp.MustCompile(`(?i)^\s*\.?(epub|mobi|pdf|djvu|fb2|azw3|cbz|cbr)\s*$`)
var controls = goquery.Single(linkControl)

const boilerplate = "nav,header,footer,aside,[role=navigation],.footer,.header,.navbar,.menu,.sidebar"

const resourceControl = "a[href],area[href],link[itemprop=contentUrl][href],link[itemprop=downloadUrl][href],meta[itemprop=contentUrl][content],meta[itemprop=downloadUrl][content]"
const linkControl = resourceControl + "," + dataControl
const dataControl = "[data-url],[data-source-url],[data-href],[data-clipboard-text],[data-magnet],[data-ed2k],[data-torrent],[data-link],[data-copy],[data-download-url],[data-download],[data-magnet-url],[data-file-url],[data-share-url],input[value]"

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
	sel.Find(resourceControl).Each(func(_ int, a *goquery.Selection) {
		attr, evidence := "href", "anchor_href"
		if a.Is("meta,link") {
			evidence = "microdata"
			if a.Is("meta") {
				attr = "content"
			}
		}
		href := unwrapP2P(strings.TrimSpace(a.AttrOr(attr, "")))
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
		if base != nil && l.Provider == Direct && a.Closest(boilerplate).Length() > 0 {
			return
		}
		f := Found{Link: l, Evidence: evidence, Label: controlLabel(a)}
		f.Row, f.RowTitle = rowInfo(a.Get(0))
		if documentFormat.MatchString(f.Label) {
			// A schedule can put a week number in the first column and a
			// different document in each following cell.
			if td := a.Closest("td"); td.Length() > 0 {
				if name := cellTitle(td); name != "" {
					f.RowTitle = name
				}
			}
		}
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
	sel.Find(dataControl).Each(func(_ int, s *goquery.Selection) {
		for _, attr := range []string{"data-source-url", "data-url", "data-href", "data-clipboard-text", "data-magnet", "data-ed2k", "data-torrent", "data-link", "data-copy", "data-download-url", "data-download", "data-magnet-url", "data-file-url", "data-share-url", "value"} {
			v := unwrapP2P(strings.TrimSpace(s.AttrOr(attr, "")))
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
			if base != nil && (attr == "data-download-url" || attr == "data-download" || attr == "data-file-url" || attr == "data-href" || attr == "data-url") && !strings.HasPrefix(v, "#") {
				if ref, err := url.Parse(v); err == nil && !ref.IsAbs() {
					v = base.ResolveReference(ref).String()
				}
			}
			l, err := Parse(v)
			if err != nil {
				continue
			}
			f := Found{Link: l, Evidence: "data_attr", Label: controlLabel(s)}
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
			if base != nil && f.Link.Provider == Direct && owner != nil && goquery.NewDocumentFromNode(owner).Closest(boilerplate).Length() > 0 {
				continue
			}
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

// File lists often render only an icon with the name in an attribute.
func controlLabel(a *goquery.Selection) string {
	for _, k := range []string{"download", "data-filename", "data-file-name"} {
		if v := clean(a.AttrOr(k, "")); v != "" {
			return v
		}
	}
	if v := clean(a.Text()); v != "" {
		return v
	}
	for _, k := range []string{"aria-label", "alt", "title"} {
		if v := clean(a.AttrOr(k, "")); v != "" && !nearbyCode.MatchString(v) {
			return v
		}
	}
	return ""
}

func clean(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.Join(strings.Fields(s), " ")
	return cutRunes(s, 200)
}

// Use only the leading text or emphasized title of the link's own cell.
// In particular, do not concatenate author names or adjacent format links.
func cellTitle(cell *goquery.Selection) string {
	for n := cell.Get(0).FirstChild; n != nil; n = n.NextSibling {
		if n.Type == html.TextNode {
			if title := clean(n.Data); title != "" {
				if len([]rune(title)) >= 5 && strings.ContainsAny(title, " .、") && !strings.HasSuffix(title, ":") && !strings.HasSuffix(title, "：") {
					return title
				}
				break
			}
		} else if n.Type == html.ElementNode {
			if n.Data == "strong" || n.Data == "b" {
				title := clean(goquery.NewDocumentFromNode(n).Text())
				if !documentFormat.MatchString(title) {
					return title
				}
			}
			break
		}
	}
	return ""
}

// Only associate headings within the closest row, never the entire listing.
func rowTitle(row *goquery.Selection) string {
	heading := row.Find("h1,h2,h3,h4,[role=heading],.papertitle,.paper-title,.pub-title,.title,.entry-title,.name,.subject,[itemprop=name],a[href*='/view/']:not([href*='#'])").First()
	if heading.Length() > 0 {
		if heading.Is("meta[itemprop=name]") {
			return clean(heading.AttrOr("content", ""))
		}
		return clean(heading.Text())
	}
	// Book catalogs often use a bold title followed by a line of format links.
	// A nested list must not donate a title to an unrelated item.
	if row.Is("li,article,.download-item,.resource-item") {
		first := row.Children().Not("a[name]:not([href])").First()
		if first.Is("p,div") {
			first = first.Children().Not("a[name]:not([href])").First()
		}
		if first.Is("strong,b") && first.Find("a[href]").Length() == 0 {
			if title := clean(first.Text()); title != "" {
				return title
			}
		}
	}
	if row.Is("tr") {
		cell := row.ChildrenFiltered("td").First()
		if cell.Find("a[href^='magnet:']").Length() == 0 {
			return clean(cell.Text())
		}
	}
	return ""
}
