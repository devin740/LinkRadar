package crawler

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/linkid"
)

const (
	flatIndex = "https://dl.flathub.org/repo/appstream/x86_64/appstream.xml.gz"
	yale      = "https://oyc.yale.edu/courses"
	standard  = "https://standardebooks.org/ebooks"
)

type releaseProject struct{ repo, name, kind string }

// Only release assets explicitly attached to stable releases in the
// publisher's own repository. Never expand arbitrary repositories or mirrors.
var freeProjects = []releaseProject{
	{"krahets/hello-algo", "Hello 算法", "book"}, {"d2l-ai/d2l-zh", "动手学深度学习", "book"},
	{"d2l-ai/d2l-en", "Dive into Deep Learning", "book"}, {"progit/progit2-zh", "Pro Git 中文版", "book"},
	{"progit/progit2", "Pro Git", "book"}, {"progit/progit2-ja", "Pro Git 日本語版", "book"},
	{"progit/progit2-es", "Pro Git en español", "book"}, {"progit/progit2-fr", "Pro Git en français", "book"},
	{"localsend/localsend", "LocalSend", "software"}, {"zhongyang219/TrafficMonitor", "TrafficMonitor", "software"},
	{"koodo-reader/koodo-reader", "Koodo Reader", "software"},
	{"JabRef/jabref", "JabRef", "software"}, {"Zettlr/Zettlr", "Zettlr", "software"},
	{"laurent22/joplin", "Joplin", "software"},
	{"rustdesk/rustdesk", "RustDesk", "software"},
	{"ShareX/ShareX", "ShareX", "software"}, {"flameshot-org/flameshot", "Flameshot", "software"},
	{"upscayl/upscayl", "Upscayl", "software"}, {"nomacs/nomacs", "nomacs", "software"},

	{"HandBrake/HandBrake", "HandBrake", "software"}, {"mifi/lossless-cut", "LosslessCut", "software"},
	{"shotcut/shotcut", "Shotcut", "software"}, {"pinta-project/pinta", "Pinta", "software"},
	{"iina/iina", "IINA", "software"},
	{"audacity/audacity", "Audacity", "software"}, {"MuseScore/MuseScore", "MuseScore", "software"},
	{"strawberrymusicplayer/strawberry", "Strawberry", "software"},
	{"thunderbird/thunderbird-android", "Thunderbird", "software"},
	{"keepassxreboot/keepassxc", "KeePassXC", "software"}, {"cryptomator/cryptomator", "Cryptomator", "software"},
	{"syncthing/syncthing", "Syncthing", "software"}, {"files-community/Files", "Files", "software"},
	{"microsoft/PowerToys", "PowerToys", "software"}, {"microsoft/terminal", "Windows Terminal", "software"},
	{"pbatard/rufus", "Rufus", "software"},
	{"ventoy/Ventoy", "Ventoy", "software"}, {"balena-io/etcher", "Etcher", "software"},
	{"PeaZip/PeaZip", "PeaZip", "software"}, {"rime/weasel", "小狼毫输入法", "software"},
	{"rime/squirrel", "鼠须管输入法", "software"}, {"fcitx5-android/fcitx5-android", "小企鹅输入法", "software"},
	{"hluk/CopyQ", "CopyQ", "software"},

	{"FreeCAD/FreeCAD", "FreeCAD", "software"}, {"openscad/openscad", "OpenSCAD", "software"},
	{"godotengine/godot", "Godot", "software"}, {"VSCodium/vscodium", "VSCodium", "software"},
	{"notepad-plus-plus/notepad-plus-plus", "Notepad++", "software"}, {"neovim/neovim", "Neovim", "software"},
	{"git-for-windows/git", "Git for Windows", "software"},
	{"DBBrowser/sqlitebrowser", "DB Browser for SQLite", "software"}, {"dbeaver/dbeaver", "DBeaver", "software"},
	{"jgraph/drawio-desktop", "draw.io", "software"}, {"AppFlowy-IO/AppFlowy", "AppFlowy", "software"},
	{"ONLYOFFICE/DesktopEditors", "ONLYOFFICE", "software"},
	{"Anuken/Mindustry", "Mindustry", "pcgame"}, {"OpenTTD/OpenTTD", "OpenTTD", "pcgame"},
	{"Cataclysm-DDA/Cataclysm-DDA", "Cataclysm DDA", "pcgame"}, {"wesnoth/wesnoth", "Battle for Wesnoth", "pcgame"},
	{"yairm210/Unciv", "Unciv", "pcgame"},
	{"shatteredpixel/shattered-pixel-dungeon", "Shattered Pixel Dungeon", "pcgame"},
	{"OpenRA/OpenRA", "OpenRA", "pcgame"}, {"Warzone2100/warzone2100", "Warzone 2100", "pcgame"},
	{"SuperTux/supertux", "SuperTux", "pcgame"}, {"endless-sky/endless-sky", "Endless Sky", "pcgame"},
	{"luanti-org/luanti", "Luanti", "pcgame"},
}

func addFreeCatalogues(m map[string]func(*catalogue, []byte) error) {
	m[flatIndex] = (*catalogue).flatApps
	m[yale] = (*catalogue).yaleCourses
	for i := 1; i <= 130; i++ {
		page := standard
		if i > 1 {
			page += "?page=" + strconv.Itoa(i)
		}
		m[page] = func(l *catalogue, b []byte) error { return l.standardBooks(page, b) }
	}
	for _, project := range freeProjects {
		m["https://api.github.com/repos/"+project.repo+"/releases/latest"] = project.read
	}
}

var assetPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,90}/[A-Za-z0-9][A-Za-z0-9_+.()-]{1,165}$`)
var supportFile = regexp.MustCompile(`(?i)(?:^|[-_.])(debug|symbols?|pdb|server|source|src|nightly|patch|checksum|sha256|update|installer-blockmap|sdk|uninstall)(?:[-_.]|$)`)
var appSuffix = regexp.MustCompile(`(?i)\.(exe|apk|msi|dmg|pkg|appimage|deb|rpm|flatpak|zip|jar|tar\.gz|tar\.xz)$`)

func (p releaseProject) read(l *catalogue, b []byte) error {
	var rel struct {
		Prerelease, Draft bool
		Assets            []struct {
			URL   string `json:"browser_download_url"`
			State string
			Size  int64
		}
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		return err
	}
	if rel.Prerelease || rel.Draft {
		return nil
	}
	root := "https://github.com/" + p.repo + "/releases/"
	for _, a := range rel.Assets {
		rest, ok := strings.CutPrefix(a.URL, root+"download/")
		if !ok || a.State != "uploaded" || a.Size < 1024 || !assetPath.MatchString(rest) || strings.Contains(rest, "..") || supportFile.MatchString(path.Base(rest)) {
			continue
		}
		name := path.Base(rest)
		lang, kind := "", p.kind
		switch kind {
		case "book":
			if !strings.HasSuffix(name, ".epub") && !strings.HasSuffix(name, ".pdf") {
				continue
			}
			lang = "en"
			switch {
			case strings.Contains(name, "_zh-") || strings.HasSuffix(p.repo, "-zh"):
				lang = "zh"
			case strings.HasSuffix(p.repo, "-fr"):
				lang = "fr"
			case strings.HasSuffix(p.repo, "-ja"):
				lang = "ja"
			case strings.HasSuffix(p.repo, "-es"):
				lang = "es"
			}
		default:
			if !appSuffix.MatchString(name) {
				continue
			}
			if kind == "pcgame" && strings.HasSuffix(name, ".apk") {
				kind = "mobilegame"
			}
		}
		l.localized(root+"latest", a.URL, p.name+" · "+name, "GitHub · "+p.repo, kind, lang)
	}
	return nil
}

var flatLicense = regexp.MustCompile(`^(?:MIT|ISC|Apache-2\.0|MPL-2\.0|BSD-[23]-Clause|Unlicense|(?:A?GPL|LGPL)-[23]\.[01](?:\+|-only|-or-later)?)$`)

type flatText struct {
	Lang  string `xml:"lang,attr"`
	Value string `xml:",chardata"`
}

func localText(texts []flatText) string {
	var primary, zh string
	for _, t := range texts {
		switch t.Lang {
		case "":
			primary = t.Value
		case "zh_CN", "zh-CN", "zh":
			zh = t.Value
		}
	}
	if primary == "" {
		return zh
	}
	if zh != "" && zh != primary {
		return primary + " · " + zh
	}
	return primary
}

// Stream a bounded manifest. Never fetch a URL supplied in AppStream metadata.
func (l *catalogue) flatApps(body []byte) error {
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer gz.Close()
	r := &io.LimitedReader{R: gz, N: 96 << 20}
	d := xml.NewDecoder(r)
	for {
		tok, err := d.Token()
		if err == io.EOF && r.N > 0 {
			return nil
		}
		if err != nil {
			return err
		}
		s, ok := tok.(xml.StartElement)
		if !ok || s.Name.Local != "component" {
			continue
		}
		var app struct {
			ID         string     `xml:"id"`
			Kind       string     `xml:"type,attr"`
			Bundle     string     `xml:"bundle"`
			Names      []flatText `xml:"name"`
			Summaries  []flatText `xml:"summary"`
			License    string     `xml:"project_license"`
			Categories []string   `xml:"categories>category"`
			Languages  []struct {
				Code     string `xml:",chardata"`
				Coverage string `xml:"percentage,attr"`
			} `xml:"languages>lang"`
		}
		if err := d.DecodeElement(&app, &s); err != nil {
			return err
		}
		if app.Kind != "desktop-application" || len(app.ID) > 180 || !flatID.MatchString(app.ID) || app.Bundle != "app/"+app.ID+"/x86_64/stable" || !flatLicense.MatchString(app.License) {
			continue
		}
		kind := "software"
		for _, c := range app.Categories {
			if c == "Game" {
				kind = "pcgame"
			}
		}
		title := localText(app.Names)
		if title == "" {
			continue
		}
		description := "Flathub · " + strings.Join(app.Categories, " ") + " · " + localText(app.Summaries) + " · " + app.License
		before := len(l.items)
		l.add("https://flathub.org/apps/"+app.ID, "https://dl.flathub.org/repo/appstream/"+app.ID+".flatpakref", title, description, kind)
		if len(l.items) == before {
			continue
		}
		// Use publisher-reported UI coverage, never the translated store listing.
		seen := map[string]bool{}
		for _, language := range app.Languages {
			coverage, err := strconv.Atoi(language.Coverage)
			code, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(language.Code), "_", "-"), "-")
			if err != nil || coverage < 80 || coverage > 100 || seen[code] {
				continue
			}
			switch code {
			case "zh", "en", "ko", "ja", "de", "fr", "es", "ru", "pt", "it", "th":
				seen[code] = true
				l.language(code, "publisher_catalogue")
			}
		}
	}
}

var flatID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+){2,}$`)

func (l *catalogue) yaleCourses(b []byte) error {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	doc.Find("td.views-field-title-1 a[href]").Each(func(_ int, a *goquery.Selection) {
		uri := "https://oyc.yale.edu" + a.AttrOr("href", "")
		if link, err := linkid.Parse(uri); err != nil || link.Provider != linkid.Yale {
			return
		}
		l.localized(yale, uri, "Open Yale Courses · "+a.Text(), "Open Yale Courses · "+strings.ReplaceAll(path.Dir(strings.TrimPrefix(uri, "https://oyc.yale.edu/")), "-", " "), "course", "en")
	})
	return nil
}
func (l *catalogue) standardBooks(page string, b []byte) error {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	doc.Find(`li[typeof="schema:Book"]`).Each(func(_ int, a *goquery.Selection) {
		uri := "https://standardebooks.org" + a.AttrOr("about", "")
		if link, err := linkid.Parse(uri); err != nil || link.Provider != linkid.StandardBooks {
			return
		}
		name := a.Find(`a[property="schema:url"] span[property="schema:name"]`).First().Text()
		l.localized(page, uri, name, "Standard Ebooks · "+strings.ReplaceAll(path.Base(path.Dir(uri)), "-", " "), "book", "en")
	})
	return nil
}

// A directory seed can contain official downloads, but is not an open proxy
// for other hosts, user uploads, tracking redirects or arbitrary attachments.
var freeOffer = regexp.MustCompile(`(?i)免费下载|免費下載|开放数据集|開放資料集|open dataset|免费软件|開源軟體|开源软件|自由软件|free download|download for free|free software|open.source|public domain|creative commons|無料ダウンロード|무료 다운로드|kostenlos herunterladen|téléchargement gratuit|descarga gratuita|download gratuito|скачать бесплатно|ดาวน์โหลดฟรี`)
var rejectOffer = regexp.MustCompile(`(?i)破解|盗版|激活码|注册机|crack|keygen|repack|trial|/uploads?/|/user/|/forum/|/comments?/`)

func (l *catalogue) rootDownloads(u *url.URL, doc *goquery.Document) {
	if policy := pageIndexPolicy(doc, nil); noIndex(policy) || strings.Contains(policy, "nofollow") {
		return
	}
	doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		if len(l.items) >= 32 {
			return
		}
		label := strings.TrimSpace(a.Text() + " " + a.AttrOr("title", ""))
		href := a.AttrOr("href", "")
		if !freeOffer.MatchString(label) || rejectOffer.MatchString(label+" "+href) || strings.ContainsAny(href, "?#%\\") || strings.Contains(href, "..") || strings.Contains(strings.ToLower(a.AttrOr("rel", "")), "nofollow") {
			return
		}
		link, e := u.Parse(href)
		if e != nil || link.Host != u.Host || link.User != nil || link.Scheme != "https" {
			return
		}
		if _, ok := linkid.ParseDirect(link.String()); !ok {
			return
		}
		kind := ""
		switch strings.ToLower(path.Ext(link.Path)) {
		case ".pdf":
			kind = "document"
		case ".epub", ".mobi", ".azw3", ".djvu":
			kind = "book"
		case ".mp4", ".webm", ".mov", ".m4v", ".ogv":
			kind = "video"
		case ".mp3", ".flac", ".ogg", ".opus", ".wav":
			kind = "music"
		case ".geojson", ".parquet", ".jsonl", ".ndjson", ".gpkg":
			kind = "dataset"
		case ".exe", ".msi", ".dmg", ".pkg", ".appimage", ".deb", ".rpm", ".apk", ".flatpak", ".msix":
			kind = "software"
		default:
			return
		}
		l.add(u.String(), link.String(), path.Base(link.Path), label, kind)
	})
}
