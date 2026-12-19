package crawler

import (
	"net"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/devin740/LinkRadar/internal/linkid"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// skipExt are link targets that are never HTML pages.
var skipExt = map[string]bool{
	"asc": true, "sig": true, "sha1": true, "sha256": true, "sha512": true, "md5": true, "minisig": true,
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "svg": true, "ico": true, "bmp": true, "avif": true,
	"css": true, "js": true, "json": true, "xml": true, "txt": true, "pdf": true, "doc": true, "docx": true, "xls": true,
	"xlsx": true, "ppt": true, "pptx": true, "zip": true, "rar": true, "7z": true, "gz": true, "tar": true, "exe": true,
	"msi": true, "dmg": true, "apk": true, "ipa": true, "iso": true, "mp3": true, "mp4": true, "mkv": true, "avi": true,
	"flv": true, "wav": true, "flac": true, "torrent": true, "woff": true, "woff2": true, "ttf": true, "eot": true,
}

// noCrawlHosts are hosts whose pages are share links or platform endpoints, not websites to
// index (the share links themselves are extracted as resources).
var noCrawlHosts = []string{
	"pan.baidu.com", "yun.baidu.com", "pan.quark.cn", "pan.xunlei.com", "drive.uc.cn", "cloud.189.cn", "h5.cloud.189.cn",
	"caiyun.139.com", "yun.139.com", "caiyun.feixin.10086.cn", "115.com", "115cdn.com", "anxia.com", "mypikpak.com",
	"alipan.com", "aliyundrive.com", "123pan.com", "123684.com", "123865.com", "123912.com", "lanzou.com", "lanzoui.com",
	"lanzoux.com", "guangyapan.com", "service.weibo.com", "connect.qq.com", "sns.qzone.qq.com", "wpa.qq.com",
	"api.whatsapp.com", "t.me", "localhost",
}

var trackingParams = map[string]bool{"spm": true, "fbclid": true, "gclid": true, "yclid": true, "mc_cid": true, "mc_eid": true,
	"from": true, "ref": true, "ref_src": true, "share_from": true, "share_source": true, "sharesource": true, "scene": true, "_t": true, "timestamp": true,
	"phpsessid": true, "sid": true, "jsessionid": true, "sessionid": true, "replytocom": true, "redirect_to": true, "redirect": true, "return": true, "returnurl": true}

// Pages that never carry resources but multiply endlessly (account pages, comment/print/
// share variants, calendars): the URL filters crawlers such as Nutch and StormCrawler ship.
var trapPath = regexp.MustCompile(`(?i)(/wp-login\.php|/wp-admin/|/wp-json/|/xmlrpc\.php|/(login|logout|signin|signup|register|reg|passport|account|member/login|user/(login|register))(\.\w+)?(/|$)|/lostpassword|/forgot|/cart/|/checkout|/print/|/share/|/comment-page-\d+|/trackback/?$|/feed/?$|/calendar/|/tag/[^/]+/page/\d{3,})`)
var trapQuery = regexp.MustCompile(`(?i)(^|&)(action=(login|register|lostpassword|logout|reply|print)|mod=(logging|register|post|misc)|do=(login|register|reply)|replytocom=|share=|print=|calendar|ical=|outlook-ical=|orderby=.*&order=|sort=.*&sort=)`)

// isTrap reports URLs whose path repeats itself or that are known endless/useless variants.
func isTrap(u *url.URL) bool {
	if trapPath.MatchString(u.Path) || trapQuery.MatchString(u.RawQuery) {
		return true
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) > 10 {
		return true
	}
	seen := map[string]int{}
	for _, sg := range segs {
		if sg == "" {
			continue
		}
		if seen[sg]++; seen[sg] >= 3 { // /a/b/a/b/a/...
			return true
		}
	}
	return strings.Count(u.RawQuery, "&") > 6
}

// Normalize resolves href against base and returns a canonical crawlable URL, or "".
func Normalize(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	low := strings.ToLower(href)
	for _, p := range []string{"javascript:", "mailto:", "tel:", "data:", "magnet:", "thunder:", "ed2k:", "sms:"} {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	u.Fragment, u.RawFragment = "", ""
	u.Host = strings.ToLower(u.Host)
	if h := u.Hostname(); net.ParseIP(h) == nil {
		ascii, err := idna.Lookup.ToASCII(h)
		if err != nil || len(ascii) > 254 || ascii == "" || ascii == "." {
			return ""
		}
		ascii = strings.TrimSuffix(ascii, ".")
		if p := u.Port(); p != "" {
			ascii = net.JoinHostPort(ascii, p)
		}
		u.Host = ascii
	}
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		u.Host = u.Hostname()
	}
	if u.Path == "" {
		u.Path = "/"
	}
	if e := strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), ".")); skipExt[e] || linkid.DirectExts[e] {
		return ""
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if strings.HasPrefix(strings.ToLower(k), "utm_") || trackingParams[strings.ToLower(k)] {
				q.Del(k)
			}
		}
		// stable order so the same page is one queue entry
		keys := make([]string, 0, len(q))
		for k := range q {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for i, k := range keys {
			for j, v := range q[k] {
				if i > 0 || j > 0 {
					b.WriteByte('&')
				}
				b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(v))
			}
		}
		u.RawQuery = b.String()
	}
	if isTrap(u) {
		return ""
	}
	s := u.String()
	if len(s) > 1000 {
		return ""
	}
	return s
}

// HostKey is the website identity of a URL: its registrable domain (eTLD+1 from the Public
// Suffix List, so news.example.com.cn and www.example.com.cn are one website while
// a.github.io and b.github.io stay two), lower-case, with the port when not the default.
func HostKey(u *url.URL) string {
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if net.ParseIP(h) == nil {
		if d, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
			h = d
		}
	}
	if p := u.Port(); p != "" && !(u.Scheme == "http" && p == "80") && !(u.Scheme == "https" && p == "443") {
		return net.JoinHostPort(h, p)
	}
	return h
}

// HomeURL is the home page of the website u belongs to.
func HomeURL(u *url.URL) string {
	return u.Scheme + "://" + strings.ToLower(u.Host) + "/"
}

// Crawlable reports whether the host may be indexed as a website at all.
func Crawlable(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	if net.ParseIP(h) != nil || !strings.Contains(h, ".") {
		return false
	}
	for _, x := range noCrawlHosts {
		if h == x || strings.HasSuffix(h, "."+x) {
			return false
		}
	}
	return true
}

// TLDHints returns classifier hints derived from the host name ("tld:gov.cn", ...).
func TLDHints(host string) []string {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if i := strings.IndexByte(h, ':'); i >= 0 {
		h = h[:i]
	}
	var out []string
	// Only match whole labels. A name like gov.uk.example.org is not a government TLD.
	labels := strings.Split(h, ".")
	if n := len(labels); n >= 3 {
		if len(labels[n-1]) == 2 && labels[n-1] != "cn" {
			switch labels[n-2] {
			case "gov", "gob", "gouv", "gobierno":
				out = append(out, "site:gov")
			case "edu", "sch":
				out = append(out, "site:edu-school")
			case "ac":
				switch labels[n-1] {
				case "uk", "jp", "kr", "nz", "in", "th", "za", "id", "il", "at":
					out = append(out, "site:edu-school")
				}
			case "go":
				switch labels[n-1] {
				case "jp", "kr", "id", "th", "ke":
					out = append(out, "site:gov")
				}
			}
		}
		switch {
		case strings.HasSuffix(h, ".readthedocs.io"), labels[0] == "developer", labels[0] == "developers":
			out = append(out, "site:tech-dev")
		case strings.HasSuffix(h, ".blogspot.com"), strings.HasSuffix(h, ".hatenablog.com"):
			out = append(out, "site:blog")
		case labels[0] == "opendata", labels[0] == "datasets", labels[0] == "researchdata":
			out = append(out, "site:research")
		}
	}
	for _, s := range []string{"gov.cn", "edu.cn", "org.cn", "ac.cn"} {
		if strings.HasSuffix(h, "."+s) {
			out = append(out, "tld:"+s)
		}
	}
	for _, s := range []string{"gov", "edu", "mil"} {
		if strings.HasSuffix(h, "."+s) {
			out = append(out, "tld:"+s)
		}
	}
	return out
}
