// Package linkid recognises, normalises and extracts share links (cloud-drive shares and
// magnet URIs) from untrusted text.
//
// Every recognised link yields a provider-specific, verified identity (provider + share id)
// used for deduplication; the original URI is kept as found and never rewritten in place.
package linkid

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Provider ids. These are link-platform attributes, never content categories.
const (
	Baidu   = "baidu"
	Quark   = "quark"
	Aliyun  = "aliyun"
	UC      = "uc"
	Xunlei  = "xunlei"
	Tianyi  = "tianyi"
	P115    = "115"
	P123    = "123"
	PikPak  = "pikpak"
	Mobile  = "mobile"
	Guangya = "guangya"
	Lanzou  = "lanzou"
	Magnet  = "magnet"
	// added for whole-web crawling
	Weiyun    = "weiyun"
	Jianguo   = "jianguoyun"
	Ctfile    = "ctfile"
	Wenshushu = "wenshushu"
	Cowtrans  = "cowtransfer"
	Feiji     = "feiji"
	Feimao    = "feimao"
	Unicom    = "unicom"
	OneDrive  = "onedrive"
	GDrive    = "gdrive"
	Mega      = "mega"
	Dropbox   = "dropbox"
	ED2K      = "ed2k"
)

var ProviderNames = map[string]string{
	Baidu: "百度网盘", Quark: "夸克网盘", Aliyun: "阿里云盘", UC: "UC网盘", Xunlei: "迅雷云盘",
	Tianyi: "天翼云盘", P115: "115网盘", P123: "123云盘", PikPak: "PikPak", Mobile: "移动云盘",
	Guangya: "光鸭云盘", Lanzou: "蓝奏云", Magnet: "磁力链接",
	Weiyun: "腾讯微云", Jianguo: "坚果云", Ctfile: "城通网盘", Wenshushu: "文叔叔", Cowtrans: "奶牛快传", Feiji: "小飞机网盘",
	Feimao: "飞猫盘", Unicom: "联通云盘", OneDrive: "OneDrive", GDrive: "Google Drive", Mega: "MEGA", Dropbox: "Dropbox", ED2K: "电驴 ed2k",
}

// Link is a recognised share link.
type Link struct {
	Provider  string      `json:"provider"`
	ShareID   string      `json:"share_id"`
	Identity  string      `json:"identity"`  // provider-scoped unique key, e.g. "1AbC" for baidu, "btih:<hex>" for magnet
	Canonical string      `json:"canonical"` // canonical URL without credentials/extraction code
	Raw       string      `json:"raw"`       // original URI exactly as found (trimmed)
	URLCode   string      `json:"url_code,omitempty"`
	Magnet    *MagnetInfo `json:"magnet,omitempty"`
}

var ErrUnsupported = errors.New("unsupported or unrecognised share link")

var (
	reShareSeg   = regexp.MustCompile(`^/s/([A-Za-z0-9_-]+)`)
	reTianyiT    = regexp.MustCompile(`^/t/([A-Za-z0-9]+)`)
	reLanzouID   = regexp.MustCompile(`^/([A-Za-z0-9]{5,20})/?$`)
	reCode4to8   = regexp.MustCompile(`^[A-Za-z0-9]{4,8}$`)
	reMobileID   = regexp.MustCompile(`(?:/w/i/|/m/i\?|#/w/i/)([A-Za-z0-9]+)`)
	reTianyiAC   = regexp.MustCompile(`(?:（访问码[：:]|\(访问码[：:])([A-Za-z0-9]{4,8})`)
	reShareID    = regexp.MustCompile(`^/([A-Za-z0-9_-]{4,64})/?$`)
	reSegID      = regexp.MustCompile(`^/(?:s|f|p|d|file|folder)/([A-Za-z0-9_!.-]{4,80})`)
	reGoogleDocs = regexp.MustCompile("^/(?:document|spreadsheets|presentation|forms)/d/([A-Za-z0-9_-]{10,})(?:/|$)")
	reGDrive     = regexp.MustCompile(`^/(?:file/d|drive/folders|drive/u/[0-9]+/folders)/([A-Za-z0-9_-]{10,})`)
	reMegaOld    = regexp.MustCompile(`^#F?!([A-Za-z0-9_-]{8})!`)
	reDropbox    = regexp.MustCompile(`^/(?:s|sh|scl/fi|scl/fo)/([A-Za-z0-9_-]{6,})`)
	reED2K       = regexp.MustCompile(`(?i)^ed2k://\|file\|([^|]+)\|([0-9]+)\|([0-9a-f]{32})\|`)
	re123Code    = regexp.MustCompile(`(?:提取码|%E6%8F%90%E5%8F%96%E7%A0%81)(?:[:：]|%EF%BC%9A)([A-Za-z0-9]{4,8})`)
)

func hostIs(h string, names ...string) bool {
	for _, n := range names {
		if h == n || h == "www."+n {
			return true
		}
	}
	return false
}

// Parse recognises one share URI. Unknown hosts return ErrUnsupported.
func Parse(raw string) (Link, error) {
	raw = strings.TrimSpace(raw)
	for _, page := range landingPages {
		if m := page.pattern.FindStringSubmatch(raw); m != nil && !strings.Contains(m[1], "..") {
			return Link{Provider: page.provider, ShareID: m[1], Identity: page.prefix + ":" + m[1], Canonical: raw, Raw: raw}, nil
		}
	}
	raw = strings.TrimRight(raw, "。，,;；)）]】'\"")
	if strings.HasPrefix(strings.ToLower(raw), "magnet:") {
		mi, err := ParseMagnet(raw)
		if err != nil {
			return Link{}, err
		}
		return Link{Provider: Magnet, ShareID: strings.TrimPrefix(strings.TrimPrefix(mi.Identity(), "btih:"), "btmh:"),
			Identity: mi.Identity(), Canonical: mi.Canonical(), Raw: raw, Magnet: &mi}, nil
	}
	if strings.HasPrefix(strings.ToLower(raw), "thunder://") {
		if d, ok := ParseDirect(raw); ok {
			return d, nil
		}
		return Link{}, ErrUnsupported
	}
	if strings.HasPrefix(strings.ToLower(raw), "ed2k://") {
		m := reED2K.FindStringSubmatch(raw)
		if m == nil {
			return Link{}, ErrUnsupported
		}
		h := strings.ToLower(m[3])
		return Link{Provider: ED2K, ShareID: h, Identity: "ed2k:" + h, Raw: raw,
			Canonical: "ed2k://|file|" + m[1] + "|" + m[2] + "|" + strings.ToUpper(h) + "|/"}, nil
	}
	// Tianyi links sometimes carry a full-width access code suffix before parsing.
	tianyiCode := ""
	if m := reTianyiAC.FindStringSubmatch(raw); m != nil {
		tianyiCode = m[1]
		if i := strings.IndexAny(raw, "（("); i > 0 {
			raw = raw[:i]
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return Link{}, ErrUnsupported
	}
	host := strings.ToLower(u.Hostname())
	path := u.EscapedPath()
	q := u.Query()
	l := Link{Raw: raw}
	set := func(provider, id, canonical string) {
		l.Provider, l.ShareID, l.Identity, l.Canonical = provider, id, id, canonical
	}
	switch {
	case host == "pan.baidu.com" || host == "yun.baidu.com":
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(Baidu, m[1], "https://pan.baidu.com/s/"+m[1])
		} else if surl := q.Get("surl"); surl != "" && strings.HasPrefix(path, "/share/init") && reAlnum(surl) {
			id := "1" + surl
			set(Baidu, id, "https://pan.baidu.com/s/"+id)
		}
		l.URLCode = q.Get("pwd")
	case host == "pan.quark.cn":
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(Quark, m[1], "https://pan.quark.cn/s/"+m[1])
		}
		l.URLCode = q.Get("pwd")
	case hostIs(host, "alipan.com", "aliyundrive.com"):
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(Aliyun, m[1], "https://www.alipan.com/s/"+m[1])
		}
	case host == "drive.uc.cn":
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(UC, m[1], "https://drive.uc.cn/s/"+m[1])
		}
	case host == "pan.xunlei.com":
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(Xunlei, m[1], "https://pan.xunlei.com/s/"+m[1])
		}
		l.URLCode = q.Get("pwd")
	case host == "cloud.189.cn" || host == "h5.cloud.189.cn":
		if m := reTianyiT.FindStringSubmatch(path); m != nil {
			set(Tianyi, m[1], "https://cloud.189.cn/t/"+m[1])
		} else if c := q.Get("code"); c != "" && reAlnum(c) {
			set(Tianyi, c, "https://cloud.189.cn/t/"+c)
		}
		l.URLCode = tianyiCode
	case hostIs(host, "115.com", "115cdn.com", "anxia.com"):
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(P115, m[1], "https://115cdn.com/s/"+m[1])
		}
		l.URLCode = q.Get("password")
	case hostIs(host, "123pan.com", "123pan.cn", "123684.com", "123685.com", "123865.com", "123912.com", "123592.com"):
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			id := m[1]
			set(P123, id, "https://www.123pan.com/s/"+id)
		}
		if m := re123Code.FindStringSubmatch(raw); m != nil {
			l.URLCode = m[1]
		}
	case hostIs(host, "mypikpak.com"):
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(PikPak, m[1], "https://mypikpak.com/s/"+m[1])
		}
	case hostIs(host, "guangyapan.com"):
		if m := reShareSeg.FindStringSubmatch(path); m != nil {
			set(Guangya, m[1], "https://www.guangyapan.com/s/"+m[1])
		}
	case host == "yun.139.com" || strings.HasSuffix(host, ".yun.139.com") || host == "caiyun.139.com" || strings.HasSuffix(host, ".caiyun.139.com") || host == "caiyun.feixin.10086.cn":
		if m := reMobileID.FindStringSubmatch(raw); m != nil {
			set(Mobile, m[1], "https://yun.139.com/shareweb/#/w/i/"+m[1])
		} else if host == "caiyun.feixin.10086.cn" {
			id := strings.Trim(path, "/")
			if reAlnum(id) {
				set(Mobile, id, "https://caiyun.feixin.10086.cn/"+id)
			}
		}
	case hostIs(host, "share.weiyun.com"):
		if m := reShareID.FindStringSubmatch(path); m != nil {
			set(Weiyun, m[1], "https://share.weiyun.com/"+m[1])
		}
	case hostIs(host, "jianguoyun.com"):
		if m := reSegID.FindStringSubmatch(path); m != nil && strings.HasPrefix(path, "/p/") {
			set(Jianguo, m[1], "https://www.jianguoyun.com/p/"+m[1])
		}
	case isCtfileHost(host):
		if m := reSegID.FindStringSubmatch(path); m != nil && (strings.HasPrefix(path, "/f/") || strings.HasPrefix(path, "/d/")) {
			set(Ctfile, m[1], "https://url.ctfile.com"+path[:2]+"/"+m[1])
		}
		l.URLCode = q.Get("p")
	case hostIs(host, "wenshushu.cn", "c.wss.ink"):
		if m := reSegID.FindStringSubmatch(path); m != nil {
			set(Wenshushu, m[1], "https://www.wenshushu.cn/f/"+m[1])
		} else if m := reShareID.FindStringSubmatch(path); m != nil && host == "c.wss.ink" {
			set(Wenshushu, m[1], "https://c.wss.ink/"+m[1])
		}
	case hostIs(host, "cowtransfer.com"):
		if m := reSegID.FindStringSubmatch(path); m != nil && strings.HasPrefix(path, "/s/") {
			set(Cowtrans, m[1], "https://cowtransfer.com/s/"+m[1])
		}
	case hostIs(host, "feijipan.com", "feijix.com", "share.feijipan.com"):
		if m := reSegID.FindStringSubmatch(path); m != nil {
			set(Feiji, m[1], "https://www.feijipan.com/s/"+m[1])
		}
	case hostIs(host, "feimaoyun.com", "jiemiyun.com"):
		if m := reSegID.FindStringSubmatch(path); m != nil {
			set(Feimao, m[1], "https://www.feimaoyun.com/s/"+m[1])
		}
	case hostIs(host, "pan.wo.cn"):
		if m := reSegID.FindStringSubmatch(path); m != nil {
			set(Unicom, m[1], "https://pan.wo.cn/s/"+m[1])
		}
	case host == "1drv.ms":
		if p := strings.Trim(u.Path, "/"); len(p) >= 6 && !strings.ContainsAny(p, " ") {
			set(OneDrive, p, "https://1drv.ms/"+p)
		}
	case host == "onedrive.live.com":
		if id := q.Get("resid"); id != "" {
			set(OneDrive, "resid:"+id, "https://onedrive.live.com/?resid="+url.QueryEscape(id))
		}
	case host == "docs.google.com":
		if m := reGoogleDocs.FindStringSubmatch(path); m != nil {
			set(GDrive, m[1], "https://drive.google.com/open?id="+m[1])
		}
	case host == "drive.google.com":
		if m := reGDrive.FindStringSubmatch(path); m != nil {
			set(GDrive, m[1], "https://drive.google.com/open?id="+m[1])
		} else if id := q.Get("id"); len(id) >= 10 && reAlnum(id) {
			set(GDrive, id, "https://drive.google.com/open?id="+id)
		}
	case hostIs(host, "mega.nz", "mega.co.nz"):
		// the decryption key lives in the fragment and is part of what users need
		if m := reSegID.FindStringSubmatch(path); m != nil && (strings.HasPrefix(path, "/file/") || strings.HasPrefix(path, "/folder/")) {
			kind := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 2)[0]
			set(Mega, m[1], "https://mega.nz/"+kind+"/"+m[1])
			if u.Fragment != "" {
				l.Canonical += "#" + u.Fragment
			}
		} else if m := reMegaOld.FindStringSubmatch("#" + u.Fragment); m != nil {
			set(Mega, m[1], "https://mega.nz/#"+u.Fragment)
		}
	case hostIs(host, "dropbox.com"):
		if m := reDropbox.FindStringSubmatch(path); m != nil {
			set(Dropbox, m[1], "https://www.dropbox.com"+u.EscapedPath())
			if key := q.Get("rlkey"); key != "" && reAlnum(key) {
				l.Canonical += "?rlkey=" + key
			}
		}
	case isLanzouHost(host):
		if m := reLanzouID.FindStringSubmatch(path); m != nil {
			// Lanzou share ids are global across its mirror domains.
			set(Lanzou, m[1], "https://www.lanzoux.com/"+m[1])
		}
	}
	if l.Provider == "" {
		if provider, id := otherShare(u); provider != "" {
			canonical := *u
			if provider != "pcloud" {
				params := u.Query()
				for k := range params {
					if k == "pwd" || k == "password" || strings.HasPrefix(k, "utm_") {
						params.Del(k)
					}
				}
				canonical.RawQuery = params.Encode()
			}
			set(provider, id, canonical.String())
		}
	}
	if l.Provider == "" {
		if d, ok := ParseDirect(raw); ok {
			return d, nil
		}
		return Link{}, ErrUnsupported
	}
	// These access parameters are required for opening the share, but
	// do not change the provider's stable identity.
	key := ""
	switch l.Provider {
	case GDrive:
		key = "resourcekey"
	case OneDrive:
		key = "authkey"
	}
	if key != "" && len(q.Get(key)) > 0 && len(q.Get(key)) <= 256 {
		canonical, _ := url.Parse(l.Canonical)
		params := canonical.Query()
		params.Set(key, q.Get(key))
		canonical.RawQuery = params.Encode()
		l.Canonical = canonical.String()
	}
	if l.URLCode == "" {
		switch l.Provider {
		case Aliyun, UC, P123, PikPak, Lanzou, Guangya, Feiji, "terabox":
			l.URLCode = q.Get("pwd")
			if l.URLCode == "" {
				l.URLCode = q.Get("password")
			}
		}
	}
	if l.URLCode != "" && !reCode4to8.MatchString(l.URLCode) {
		l.URLCode = ""
	}
	return l, nil
}

// isCtfileHost: 城通网盘 serves shares from ctfile.com and many mirror domains.
func isCtfileHost(h string) bool {
	for _, d := range []string{"ctfile.com", "545c.com", "u062.com", "474b.com", "306t.com", "089u.com", "z701.com", "590m.com", "u7e.com", "t00y.com", "707a.com", "2k8.cc"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

func isLanzouHost(h string) bool {
	// e.g. www.lanzoux.com, xiaodao.lanzout.com, wwi.lanzoui.com
	parts := strings.Split(h, ".")
	if len(parts) < 2 {
		return false
	}
	base := parts[len(parts)-2]
	return strings.HasPrefix(base, "lanzou") && len(base) <= 8 && parts[len(parts)-1] == "com"
}

func reAlnum(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// ShareURLWithCode returns a convenient URL for users. Only providers whose web client
// documents a pwd query parameter get the code appended; others return Canonical.
func (l Link) ShareURLWithCode(code string) string {
	if code == "" {
		return l.Canonical
	}
	switch l.Provider {
	case Baidu, Xunlei, Quark:
		return l.Canonical + "?pwd=" + url.QueryEscape(code)
	case P115:
		return l.Canonical + "?password=" + url.QueryEscape(code)
	}
	return l.Canonical
}
