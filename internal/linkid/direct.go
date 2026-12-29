package linkid

import (
	"encoding/base64"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Direct is an ordinary download link: an http(s) URL of a downloadable file (archive,
// installer, disk image, package, torrent file, e-book, audio/video file). Thunder links
// (thunder://, base64 of "AA<url>ZZ") are decoded to the URL they carry.
const Direct = "direct"

// A publisher detail page must never be probed or advertised as a direct file.
// Only accept canonical, public catalogue identifiers, without query strings.
const (
	Gutenberg     = "gutenberg"
	Prelinger     = "prelinger"
	Luanti        = "luanti"
	LibriVox      = "librivox"
	OpenData      = "opendata"
	Steam         = "steam"
	Yale          = "yale"
	StandardBooks = "standardebooks"
)

var landingPages = []struct {
	provider, prefix string
	pattern          *regexp.Regexp
}{
	{"doi", "doi", regexp.MustCompile(`^https://doi[.]org/(10[.][0-9]{4,9}/[a-z0-9][a-z0-9._/-]{1,155})$`)},
	{"jmlr", "jmlr", regexp.MustCompile(`^https://www[.]jmlr[.]org/papers/(v[1-9][0-9]?/[a-z0-9-]{2,55})[.]html$`)},
	{"ntuocw", "ntuocw", regexp.MustCompile(`^https://ocw[.]aca[.]ntu[.]edu[.]tw/courses/([0-9]{2,3}[A-Z][0-9]{3}[A-Z]?)$`)},
	{"nthuocw", "nthuocw", regexp.MustCompile(`^https://ocw[.]nthu[.]edu[.]tw/courses/([1-9][0-9]{0,4})$`)},
	{"statscn", "statscn", regexp.MustCompile(`^https://www[.]stats[.]gov[.]cn/sj/(ndsj/20[0-9]{2}/indexch[.]htm|zxfb/20[0-9]{4}/t20[0-9]{6}_[0-9]{5,9}[.]html)$`)},
	{"whitepaper", "whitepaper", regexp.MustCompile(`^https://www[.]gov[.]cn/zhengce/(20[0-9]{4}/content_[0-9]{5,9})[.]htm$`)},
	{"w3c", "w3c", regexp.MustCompile(`^https://www[.]w3[.]org/TR/([A-Za-z0-9][A-Za-z0-9._-]{1,100})/$`)},
	{"arxiv", "arxiv", regexp.MustCompile(`^https://arxiv[.]org/abs/([0-9]{4}[.][0-9]{4,5})$`)},
	{"europepmc", "epmc", regexp.MustCompile(`^https://europepmc[.]org/articles/(PMC[1-9][0-9]{0,9})$`)},
	{"hal", "hal", regexp.MustCompile(`^https://hal[.]science/([a-z][a-z0-9-]{0,39}-[0-9]{8})$`)},
	{"acl", "acl", regexp.MustCompile(`^https://aclanthology[.]org/([0-9]{4}[.][a-z0-9-]+[.][1-9][0-9]{0,4})/$`)},
	{"pmlr", "pmlr", regexp.MustCompile(`^https://proceedings[.]mlr[.]press/(v[1-9][0-9]{0,3}/[a-zA-Z0-9_-]{2,85})[.]html$`)},
	{Yale, "yale", regexp.MustCompile(`^https://oyc[.]yale[.]edu/([a-z-]{2,65}/[a-z]{2,8}-[0-9]{2,4}[ab]?(-[0-9]{2})?)$`)},
	{StandardBooks, "se", regexp.MustCompile(`^https://standardebooks[.]org/ebooks/([a-z0-9_-]+/[a-z0-9_-]+(?:/[a-z0-9_-]+){0,3})$`)},
	{Gutenberg, "pg", regexp.MustCompile(`^https://www\.gutenberg\.org/ebooks/([1-9][0-9]{0,6})$`)},
	{Prelinger, "prelinger", regexp.MustCompile(`^https://archive\.org/details/([a-zA-Z0-9][a-zA-Z0-9_.-]{0,99})$`)},
	{LibriVox, "lv", regexp.MustCompile(`^https://librivox\.org/([a-z0-9][a-z0-9_-]{1,200})/$`)},
	{OpenData, "data", regexp.MustCompile(`^https://(data\.gov\.tw/dataset/[1-9][0-9]{0,9}|(?:data\.gov\.hk/tc-data/dataset/|data\.gov\.au/data/dataset/|data\.gov\.lv/dati/dataset/|data\.gov\.mk/dataset/|data\.gov\.ua/dataset/)[A-Za-z0-9_-]{2,160})$`)},
	{Steam, "steam", regexp.MustCompile(`^https://store\.steampowered\.com/app/([1-9][0-9]{0,9})/$`)},
	{Luanti, "luanti", regexp.MustCompile(`^https://content\.luanti\.org/packages/([A-Za-z0-9_-]+/[a-z0-9_]+)/$`)},
}

func IsLandingPage(provider string) bool {
	for _, page := range landingPages {
		if provider == page.provider {
			return true
		}
	}
	return false
}
func init() {
	ProviderNames["doi"] = "DOI"
	ProviderNames["jmlr"] = "JMLR"
	ProviderNames["ntuocw"] = "NTU OCW"
	ProviderNames["nthuocw"] = "NTHU OCW"
	ProviderNames["statscn"] = "国家统计局"
	ProviderNames["whitepaper"] = "中国政府网"
	ProviderNames["w3c"] = "W3C"
	ProviderNames["arxiv"] = "arXiv"
	ProviderNames["europepmc"] = "Europe PMC"
	ProviderNames["hal"] = "HAL"
	ProviderNames["acl"] = "ACL Anthology"
	ProviderNames["pmlr"] = "PMLR"
	ProviderNames[Yale] = "Open Yale Courses"
	ProviderNames[StandardBooks] = "Standard Ebooks"
	ProviderNames[Direct] = "直链下载"
	ProviderNames[Gutenberg] = "Project Gutenberg"
	ProviderNames[Prelinger] = "Internet Archive"
	ProviderNames[Steam] = "Steam"
	ProviderNames[Luanti] = "Luanti"
	ProviderNames[LibriVox] = "LibriVox"
	ProviderNames[OpenData] = "开放数据"
}

// DirectExts are file types whose links are downloads worth indexing. Documents such as PDF
// or DOC are left out: sites link them for reading (manuals, notices), not as resources.
var DirectExts = map[string]bool{
	"zip": true, "rar": true, "7z": true, "tar": true, "gz": true, "tgz": true, "bz2": true, "xz": true, "zst": true,
	"iso": true, "img": true, "esd": true, "wim": true, "vhd": true, "vhdx": true,
	"exe": true, "msi": true, "msix": true, "appx": true, "apk": true, "xapk": true, "apks": true, "ipa": true, "dmg": true, "pkg": true,
	"deb": true, "rpm": true, "appimage": true, "flatpak": true, "snap": true, "jar": true,
	"torrent": true, "cbz": true, "cbr": true, "djvu": true, "fb2": true, "m4b": true,
	"arrow": true, "osm": true, "pbf": true, "nc": true, "fits": true, "cb7": true, "oga": true, "ogv": true, "aiff": true, "alac": true, "aab": true, "qcow2": true,
	"parquet": true, "jsonl": true, "hdf5": true, "ndjson": true, "geojson": true,
	"m4a": true, "ogg": true, "wav": true, "opus": true, "aac": true,
	"epub": true, "mobi": true, "azw3": true,
	"webm": true, "m4v": true, "mov": true, "zim": true, "gpkg": true, "h5": true,
	"mkv": true, "mp4": true, "avi": true, "rmvb": true, "flac": true, "ape": true, "mp3": true,
}

var flatpakReference = regexp.MustCompile(`^https://dl[.]flathub[.]org/repo/appstream/([A-Za-z][A-Za-z0-9_-]*(?:[.][A-Za-z0-9_-]+){2,})[.]flatpakref$`)

// FlathubPage returns the installation page for a canonical catalogue reference.
func FlathubPage(raw string) string {
	if m := flatpakReference.FindStringSubmatch(raw); m != nil {
		return "https://flathub.org/apps/" + m[1]
	}
	return ""
}

// A Kiwix Metalink is a download descriptor, not the ZIM itself.
// Do not enable arbitrary .meta4 URLs or resolve the listed mirrors.
var kiwixMetalink = regexp.MustCompile(`^https://lb\.download\.kiwix\.org/zim/[a-zA-Z0-9_-]+/[a-zA-Z0-9_-][a-zA-Z0-9._-]*\.zim\.meta4$`)

// Project Gutenberg exposes ebook formats through extension-like routes.
var gutenbergEPUB = regexp.MustCompile(`^https://www[.]gutenberg[.]org/ebooks/[0-9]+[.]epub3?[.](no)?images$`)

// The publisher exposes versioned PDFs without a file extension.
var arxivPDF = regexp.MustCompile(`^https://arxiv[.]org/pdf/[0-9]{4}[.][0-9]{4,5}v[1-9][0-9]{0,2}$`)

// Only public document endpoints of the supported catalogues. Do not
// broaden ordinary page extraction to arbitrary PDF attachments.
var publisherPDF = regexp.MustCompile(`^https://(?:github[.]com/(?:krahets/hello-algo|d2l-ai/d2l-(?:zh|en)|progit/progit2(?:-zh|-fr|-ja|-es)?)/releases/download/[A-Za-z0-9._+-]+/[A-Za-z0-9_.+-]+[.]pdf|assets\.openstax\.org/oscms-prodcms/media/documents/[a-zA-Z0-9_().-]+\.pdf|documents\.worldbank\.org/curated/en/[0-9]{12,22}/pdf/[a-zA-Z0-9_.-]+\.pdf|www\.storybookscanada\.ca/pdf/[a-z]{2}/[a-z]{2}-[0-9]{4}_read\.pdf|www\.rfc-editor\.org/rfc/rfc[1-9][0-9]{0,4}\.pdf)$`)

// Exact publisher-owned public document directories. These rules are
// shared with the catalogue readers so a link cannot widen their scope.
var openManualPDF = regexp.MustCompile(`^https://(?:zh[.]d2l[.]ai/pdf/Dive-into-Deep-Learning-(?:mxnet|tensorflow|pytorch|jax)|www[.]postgresql[.]org/files/documentation/pdf/[0-9]{2}/postgresql-[0-9]{2}-A4|www[.]debian[.]org/doc/manuals/[a-z0-9-]+/[A-Za-z0-9_.-]+|docs[.]gimp[.]org/[0-9][.][0-9]/pdf/gimp-keys-[A-Za-z_]+|www[.]gnu[.]org/software/(?:bash|make|coreutils|grep|sed)/manual/[a-z]+|www[.]chnmuseum[.]cn/shxg/zlxz/pdfdown/[0-9]{6}/P[0-9]{14,25}|www[.]yearbook[.]gov[.]hk/20[0-9]{2}/[st]c/pdf/(?:Facts|Events|Appendices|S?C[0-9]{2}))[.]pdf$`)

// Limit official statistics and grant notices to their respective publication trees.
var agencyPDF = regexp.MustCompile(`^https://(?:www[.]mot[.]gov[.]cn/shuju/(?:tongjishuju/(?:minhang|tielu)|fenxigongbao/hangyegongbao|yunjiazhishu/cjhangyunzsfx)/20[0-9]{4}/P[0-9]{20,24}|www[.]nsfc[.]gov[.]cn/u/cms/www/20[0-9]{4}/[0-9a-z]{8,22})[.]pdf$`)

func PublisherPDF(raw string) bool {
	return !strings.Contains(raw, "..") && (publisherPDF.MatchString(raw) || openManualPDF.MatchString(raw) || agencyPDF.MatchString(raw))
}

func ArxivPDF(raw string) bool { return arxivPDF.MatchString(raw) }

func KiwixMetalink(raw string) bool {
	return len(raw) <= 500 && kiwixMetalink.MatchString(raw)
}

// ParseDirect recognises a direct download URL (absolute, or already resolved).
func ParseDirect(raw string) (Link, bool) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(raw), "thunder://") {
		b, err := base64.StdEncoding.DecodeString(strings.TrimRight(raw[len("thunder://"):], "/"))
		if err != nil {
			return Link{}, false
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(string(b), "AA"), "ZZ")
		if l, err := Parse(inner); err == nil {
			l.Raw = raw
			return l, true
		}
		l, ok := ParseDirect(inner)
		if ok {
			l.Raw = raw
		}
		return l, ok
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return Link{}, false
	}
	p, err := url.PathUnescape(u.EscapedPath())
	if err != nil {
		p = u.Path
	}
	e := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	if !DirectExts[e] && !flatpakReference.MatchString(raw) && !KiwixMetalink(raw) && !gutenbergEPUB.MatchString(raw) && !ArxivPDF(raw) && !PublisherPDF(raw) {
		return Link{}, false
	}
	return directIdentity(u, raw)
}

// AttachmentIdentity is only for verified distribution records or exact local
// identity lookups. ParseDirect deliberately does not admit document suffixes.
func AttachmentIdentity(raw string) (Link, bool) {
	u, err := url.Parse(raw)
	if err != nil || !AttachmentURL(u, "") {
		return Link{}, false
	}
	return directIdentity(u, raw)
}
func directIdentity(u *url.URL, raw string) (Link, bool) {
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	u.Fragment = ""
	id := "dl:" + host + u.EscapedPath()
	if u.RawQuery != "" && len(u.RawQuery) < 200 && !strings.Contains(strings.ToLower(u.RawQuery), "token") &&
		!strings.Contains(strings.ToLower(u.RawQuery), "sign") && !strings.Contains(strings.ToLower(u.RawQuery), "expires") {
		id += "?" + u.RawQuery // a query that names the file is part of it; expiring signatures are not
	} else {
		u.RawQuery = ""
	}
	if len(id) > 600 {
		return Link{}, false
	}
	return Link{Provider: Direct, ShareID: id, Identity: id, Canonical: u.String(), Raw: raw}, true
}

// FileName is the file name of a direct link (for titles when a page has none).
func FileName(l Link) string {
	if l.Provider != Direct {
		return ""
	}
	u, err := url.Parse(l.Canonical)
	if err != nil {
		return ""
	}
	n, _ := url.PathUnescape(path.Base(u.EscapedPath()))
	return n
}

// FileTitle turns a file name into a readable title: "joe-crotty-trust.mp3" -> "joe crotty trust".
func FileTitle(l Link) string {
	n := FileName(l)
	low := strings.ToLower(n)
	for _, ext := range []string{".tar.gz", ".tar.xz", ".tar.bz2", ".tar.zst"} {
		if strings.HasSuffix(low, ext) {
			n = n[:len(n)-len(ext)]
			low = ""
			break
		}
	}
	if low != "" {
		if i := strings.LastIndexByte(n, '.'); i > 0 {
			n = n[:i]
		}
	}
	n = strings.NewReplacer("-", " ", "_", " ", "+", " ", ".", " ").Replace(n)
	return strings.Join(strings.Fields(n), " ")
}
