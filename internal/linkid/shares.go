package linkid

import (
	"net/url"
	"regexp"
	"strings"
)

// Each pattern is anchored to a public share route. Never accept a home,
// search, account, or a similarly named third-party domain as a share.
type shareRoute struct {
	host, provider, name string
	pattern              *regexp.Regexp
}

var routes = []shareRoute{
	{"cloud.mail.ru", "mailru", "Облако Mail", regexp.MustCompile("^/public/([a-zA-Z0-9_-]{3,32}/[a-zA-Z0-9_-]{5,64})/?$")},
	{"swisstransfer.com", "swisstransfer", "SwissTransfer", regexp.MustCompile("^/d/([a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12})/?$")},
	{"we.tl", "wetransfer", "WeTransfer", regexp.MustCompile("^/t-([a-zA-Z0-9]{6,32})/?$")},
	{"workupload.com", "workupload", "Workupload", regexp.MustCompile("^/((?:file|archive)/[a-zA-Z0-9_-]{6,32})/?$")},
	{"drive.proton.me", "protondrive", "Proton Drive", regexp.MustCompile("^/urls/([a-zA-Z0-9_-]{8,64})/?$")},
	{"icloud.com", "icloud", "iCloud Drive", regexp.MustCompile("^/iclouddrive/([a-zA-Z0-9_-]{12,80})/?$")},
	{"koofr.eu", "koofr", "Koofr", regexp.MustCompile("^/links/([a-zA-Z0-9_-]{8,64})/?$")},
	{"gofile.io", "gofile", "GoFile", regexp.MustCompile("^/d/([a-zA-Z0-9_-]{4,64})/?$")},
	{"pixeldrain.com", "pixeldrain", "Pixeldrain", regexp.MustCompile("^/([ul]/[a-zA-Z0-9_-]{5,64})/?$")},
	{"mediafire.com", "mediafire", "MediaFire", regexp.MustCompile("^/(?:file|folder|download)/([a-zA-Z0-9]{6,64})(?:/|$)")},
	{"box.com", "box", "Box", regexp.MustCompile("^/s/([a-zA-Z0-9_-]{8,128})/?$")},
	{"app.box.com", "box", "Box", regexp.MustCompile("^/s/([a-zA-Z0-9_-]{8,128})/?$")},
	{"disk.yandex.ru", "yandex", "Yandex Disk", regexp.MustCompile("^/([di]/[a-zA-Z0-9_-]{6,128})(?:/|$)")},
	{"disk.yandex.com", "yandex", "Yandex Disk", regexp.MustCompile("^/([di]/[a-zA-Z0-9_-]{6,128})(?:/|$)")},
	{"yadi.sk", "yandex", "Yandex Disk", regexp.MustCompile("^/([di]/[a-zA-Z0-9_-]{6,128})(?:/|$)")},
	{"terabox.com", "terabox", "TeraBox", reShareSeg},
	{"1024tera.com", "terabox", "TeraBox", reShareSeg},
	{"teraboxapp.com", "terabox", "TeraBox", reShareSeg},
	{"freeterabox.com", "terabox", "TeraBox", reShareSeg},
	{"4shared.com", "4shared", "4shared", regexp.MustCompile("^/(?:file|folder|video|audio|zip|rar|office|photo|music|document)/([a-zA-Z0-9_-]{5,64})(?:/|$)")},
	{"pan.huang1111.cn", "huang1111", "黄1111网盘", reShareSeg},
	{"send.cm", "sendcm", "Send.cm", regexp.MustCompile("^/((?:s/)?[a-zA-Z0-9]{8,24})/?$")},
	{"wormhole.app", "wormhole", "Wormhole", regexp.MustCompile("^/([a-zA-Z0-9_-]{5,64})/?$")},
	{"pcloud.link", "pcloud", "pCloud", regexp.MustCompile("^/publink/show$")},
	{"u.pcloud.link", "pcloud", "pCloud", regexp.MustCompile("^/publink/show$")},
	{"e.pcloud.link", "pcloud", "pCloud", regexp.MustCompile("^/publink/show$")},
}

func init() {
	for _, r := range routes {
		ProviderNames[r.provider] = r.name
	}
}

func otherShare(u *url.URL) (provider, id string) {
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, r := range routes {
		if h != r.host {
			continue
		}
		m := r.pattern.FindStringSubmatch(u.EscapedPath())
		if m == nil {
			continue
		}
		if r.provider == "pcloud" {
			code := u.Query().Get("code")
			if len(code) >= 8 && len(code) <= 128 && reAlnum(code) {
				return r.provider, code
			}
			continue
		}
		if r.provider == "wormhole" && u.Fragment == "" {
			continue
		}
		if len(m[1]) >= 4 && len(m[1]) <= 130 {
			return r.provider, m[1]
		}
	}
	return "", ""
}
