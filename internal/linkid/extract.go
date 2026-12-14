package linkid

import (
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// Found is a link located in untrusted page text, with any nearby extraction code.
type Found struct {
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
	"dropbox.com", "*.dropbox.com",
}

// allLinks matches magnet URIs, ed2k file links and URLs on the share hosts (plus Lanzou's
// many mirror domains: lanzou*.com). Built from shareHosts.
var allLinks = func() *regexp.Regexp {
	var hosts []string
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
		`magnet:\?[^\s'"<>]*xt=urn:bt(?:ih|mh):[a-z0-9]+[^\s'"<>]*` +
		`|ed2k://\|file\|[^|\s]+\|[0-9]+\|[0-9a-f]{32}\|(?:[^\s'"<>]*?\|/)?` +
		`|https?://` + host + `(?::[0-9]+)?(?:/[^\s'"<>()（）\[\]，。]*)?(?:（访问码[：:][a-z0-9]+）)?`)
}()

// nearbyCode reads an extraction code (4-6 letters/digits) written after a label such as
// "提取码：" in the text following a link.
var nearbyCode = regexp.MustCompile(`(?i)(?:提取码|访问码|提取密码|密码|pwd|code)\s*[：:=]?\s*([a-z0-9]{4,6})(?:[^a-z0-9]|$)`)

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
	sel.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		href := strings.TrimSpace(a.AttrOr("href", ""))
		l, err := Parse(href)
		if err != nil {
			return
		}
		f := Found{Link: l, Evidence: "anchor_href", Label: clean(a.Text())}
		switch {
		case l.URLCode != "":
			f.Code, f.CodeEvidence = l.URLCode, "url_param"
		case l.Provider == Magnet:
		default:
			if m := nearbyCode.FindStringSubmatch(a.AttrOr("title", "")); m != nil {
				f.Code, f.CodeEvidence = m[1], "title_attr"
			} else if m := nearbyCode.FindStringSubmatch(a.Text()); m != nil {
				f.Code, f.CodeEvidence = m[1], "anchor_text"
			} else {
				// text right after the anchor within its parent block
				pt := a.Parent().Text()
				at := a.Text()
				if i := strings.Index(pt, at); i >= 0 && at != "" {
					after := cutRunes(pt[i+len(at):], 40)
					if m := nearbyCode.FindStringSubmatch(after); m != nil {
						f.Code, f.CodeEvidence = m[1], "nearby_text"
					}
				}
			}
		}
		add(f)
	})
	// Links carried in data attributes of buttons (e.g. data-source-url + data-source-password).
	sel.Find("[data-source-url],[data-url],[data-href],[data-clipboard-text]").Each(func(_ int, s *goquery.Selection) {
		for _, attr := range []string{"data-source-url", "data-url", "data-href", "data-clipboard-text"} {
			v := strings.TrimSpace(s.AttrOr(attr, ""))
			if v == "" {
				continue
			}
			l, err := Parse(v)
			if err != nil {
				continue
			}
			f := Found{Link: l, Evidence: "data_attr", Label: clean(s.Text())}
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
	for _, f := range ExtractText(sel.Text()) {
		add(f)
	}
	return out
}

func clean(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.Join(strings.Fields(s), " ")
	return cutRunes(s, 200)
}
