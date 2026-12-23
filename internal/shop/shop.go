// Package shop builds a client catalog from public GitHub release metadata.
// No requests to GitHub are made while rendering the store.
package shop

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

type App struct {
	Repo, Name, Cat, Alt, Description, License, Version, Published string
	Stars                                                          int
	Topics                                                         []string
	Packages                                                       []Package
}
type Package struct {
	OS, Arch, File, URL string
	Size                int64
	Digest              string `json:",omitempty"`
}

func (p Package) MB() string { return fmt.Sprintf("%.1f MB", float64(p.Size)/(1<<20)) }

type Asset struct {
	Name, State, Digest string
	URL                 string `json:"browser_download_url"`
	Size                int64
}
type Release struct {
	Tag               string `json:"tag_name"`
	Published         string `json:"published_at"`
	Draft, Prerelease bool
	Assets            []Asset
}

var (
	repoName = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[.a-zA-Z0-9_-]+$`)
	digest   = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	reject   = regexp.MustCompile(`(?i)(^|[._ -])(debug(info|source)?|dbgsym|addon|help|alpine[0-9.]*|symbols?|pdbs?|dsyms?|src|source[s]?|sdk|cli|server|headless|unsigned|updater|portableapps|bootstrap|test|nightly|delta|checksums?|crashpad|driver|benchmark|uninstall|deps|libraries|tools|debugsymbols|patch)([._ -]|$)`)
	license  = regexp.MustCompile(`^(MIT|ISC|BSD-[23]-Clause|Apache-2.0|MPL-2.0|EPL-2.0|Unlicense|Zlib|(A|L)?GPL-[23][.][01](-only|-or-later)?)$`)
	win      = regexp.MustCompile(`(^|[-_. ])win(dows)?(32|64)?([-_. ]|$)`)
	arm      = regexp.MustCompile(`(^|[-_. ])(arm64|aarch64|armv8|apple|silicon|m1)([-_. ]|$)`)
	x86      = regexp.MustCompile(`(^|[-_. ])(x86|win32|ia32|i[3-6]86|32bit)([-_. ]|$)`)
)

func (a App) ValidAsset(p Package) bool {
	if !repoName.MatchString(a.Repo) || strings.Contains(a.Repo, "..") || strings.HasSuffix(a.Repo, "/.") || a.Version == "" || p.File == "" || p.Size < 1 || len(p.File) > 255 {
		return false
	}
	for _, v := range []string{a.Version, p.File} {
		if v == "." || v == ".." || strings.ContainsAny(v, "/\\\r\n\x00") {
			return false
		}
	}
	u, e := url.Parse(p.URL)
	return e == nil && u.Scheme == "https" && u.Host == "github.com" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == "/"+a.Repo+"/releases/download/"+a.Version+"/"+p.File
}

func installer(file string) (string, string) {
	f := strings.ToLower(file)
	if reject.MatchString(f) || strings.HasSuffix(f, ".src.rpm") {
		return "", ""
	}
	var os string
	switch path.Ext(f) {
	case ".exe", ".msi", ".msix", ".msixbundle":
		os = "Windows"
	case ".dmg", ".pkg":
		os = "macOS"
	case ".appimage", ".deb", ".rpm", ".flatpak", ".snap":
		os = "Linux"
	case ".apk":
		os = "Android"
	case ".zip", ".7z":
		switch {
		case win.MatchString(f):
			os = "Windows"
		case strings.Contains(f, "macos") || strings.Contains(f, "darwin") || strings.Contains(f, "osx"):
			os = "macOS"
		case strings.Contains(f, "linux"):
			os = "Linux"
		default:
			return "", ""
		}
	default:
		return "", ""
	}
	arch := ""
	switch {
	case strings.Contains(f, "arm64"):
		arch = "ARM64"
	case strings.Contains(f, "universal") || strings.Contains(f, "noarch"):
		arch = "Universal"
	case arm.MatchString(f):
		arch = "ARM64"
	case strings.Contains(f, "arm32") || strings.Contains(f, "armv7") || strings.Contains(f, "armhf") || strings.Contains(f, "armeabi"):
		arch = "ARM"
	case strings.Contains(f, "x64") || strings.Contains(f, "x86_64") || strings.Contains(f, "x86-64") || strings.Contains(f, "amd64") || strings.Contains(f, "intel") || strings.Contains(f, "win64"):
		arch = "x64"
	case x86.MatchString(f) || strings.HasSuffix(f, "x86.apk"):
		arch = "x86"
	case strings.Contains(f, "riscv") || strings.Contains(f, "ppc64") || strings.Contains(f, "s390") || strings.Contains(f, "loong") || strings.Contains(f, "mips"):
		return "", ""
	}
	return os, arch
}
func priority(p Package) int {
	score := map[string]int{"Universal": 100, "x64": 80, "": 60, "ARM64": 40, "x86": 20}[p.Arch]
	if p.OS == "Android" && p.Arch == "ARM64" {
		score = 85
	}
	switch strings.ToLower(path.Ext(p.File)) {
	case ".dmg", ".appimage", ".exe", ".apk":
		score += 6
	case ".msi", ".deb", ".pkg":
		score += 5
	case ".rpm", ".msixbundle":
		score += 4
	}
	if strings.Contains(strings.ToLower(p.File), "setup") || strings.Contains(strings.ToLower(p.File), "installer") {
		score++
	}
	if strings.Contains(strings.ToLower(p.File), "mono") {
		score -= 2
	}
	return score
}

func OpenLicense(spdx string) bool { return license.MatchString(spdx) }

func Build(a App, r Release) (App, bool) {
	if r.Draft || r.Prerelease || len(r.Published) < 10 || len(r.Tag) > 100 {
		return App{}, false
	}
	a.Version = r.Tag
	a.Published = r.Published[:10]
	a.Packages = nil
	if a.Cat == "" {
		a.Cat = classify(a)
	}
	if a.Cat == "" {
		return App{}, false
	}
	seen := map[string]bool{}
	for _, asset := range r.Assets {
		if asset.State != "uploaded" || seen[asset.URL] {
			continue
		}
		os, arch := installer(asset.Name)
		if os == "" {
			continue
		}
		p := Package{OS: os, Arch: arch, File: asset.Name, URL: asset.URL, Size: asset.Size}
		if !a.ValidAsset(p) {
			continue
		}
		if digest.MatchString(asset.Digest) {
			p.Digest = asset.Digest
		}
		a.Packages = append(a.Packages, p)
		seen[asset.URL] = true
	}
	sort.SliceStable(a.Packages, func(i, j int) bool { return priority(a.Packages[i]) > priority(a.Packages[j]) })
	if len(a.Topics) > 10 {
		a.Topics = a.Topics[:10]
	}
	return a, len(a.Packages) > 0
}

// Ordered, word-bounded rules. Project topics carry more evidence than a
// word in the marketing copy. Avoid mistaking SDKs for client applications.
var rules = []struct {
	cat     string
	pattern *regexp.Regexp
}{
	{"video", regexp.MustCompile(`(?i)(?:\b(?:screen recorder|streaming|multimedia|media player|video editor|video player|video)\b|录屏|视频|動画|vídeo|видео)`)},
	{"music", regexp.MustCompile(`(?i)(?:\b(?:audio|music|midi|player audio|podcast|musique|musik)\b|音乐|音频|音楽|música|музык)`)},
	{"design", regexp.MustCompile(`(?i)(?:\b(?:photo|graphics|drawing|image viewer|image processing|color picker|image converter|image optimization|image editor|vector graphics|cad|3d modeling|pixel art|animation)\b|图像|绘画|画像|дизайн)`)},
	{"notes", regexp.MustCompile(`(?i)(?:\b(?:markdown|notebook|knowledge base|note taking|notes|notizen)\b|笔记|ノート|замет)`)},
	{"office", regexp.MustCompile(`(?i)(?:\b(?:pdf|document|spreadsheet|office|diagram|ebook|epub|reader|lecteur)\b|阅读|文档|電子書籍|книг)`)},
	{"education", regexp.MustCompile(`(?i)(?:\b(?:education|flashcards|learning|dictionary|education app|language learning|apprentissage)\b|学习|教育|辞書)`)},
	{"science", regexp.MustCompile(`(?i)(?:\b(?:astronomy|mathematics|statistics|astronomie)\b|科学|数学|化学)`)},
	{"security", regexp.MustCompile(`(?i)(?:\b(?:encryption|password manager|authenticator|privacy|2fa)\b|密码|加密|認証|contraseña)`)},
	{"files", regexp.MustCompile(`(?i)(?:\b(?:file manager|file sharing|cloud storage|sync client|ftp client|file browser|file renamer|file transfer|archiver|file sync|file explorer|download manager|archivos|fichiers|dateien)\b|文件|网盘|ファイル)`)},
	{"community", regexp.MustCompile(`(?i)(?:\b(?:messenger|chat|messaging|social network|matrix client|social media|messaging app|mail client|mastodon|email|telegram)\b|聊天|社交|邮箱|チャット|邮件)`)},
	{"dev", regexp.MustCompile(`(?i)(?:\b(?:ide|terminal|code editor|developer tools|git client|sql|database|api client|debugger|developer tool|code formatter|text editor|git gui|docker desktop|android development|http client|linux terminal)\b|开发工具|终端|代码编辑|開発)`)},
	{"games", regexp.MustCompile(`(?i)(?:\b(?:game launcher|game engine|gaming|game|emulator|juegos)\b|游戏|ゲーム|игр)`)},
	{"tools", regexp.MustCompile(`(?i)(?:\b(?:remote desktop|browser|calculator|system utility|productivity|desktop app|desktop application|screenshot|navegador|window manager|macos app|menubar|menu bar|clipboard manager|android app|desktop client|application launcher|system monitor|battery|screen capture|personal assistant|desktop utility|task manager|window switcher)\b|截图|浏览器|工具|桌面应用|デスクトップ)`)},
}
var nonClient = regexp.MustCompile(`(?i)\b(sdk|framework|command line|cli|daemon|headless|server only|template|boilerplate|library|plugin|bindings)\b|命令行|脚手架`)

func classify(a App) string {
	norm := strings.NewReplacer("-", " ", "_", " ")
	tags := norm.Replace(strings.Join(a.Topics, " "))
	desc := norm.Replace(a.Name + " " + a.Description)
	if nonClient.MatchString(tags) || nonClient.MatchString(desc) {
		return ""
	}
	result := ""
	best := 0
	for _, r := range rules {
		score := 0
		if r.pattern.MatchString(tags) {
			score += 3
		}
		if r.pattern.MatchString(desc) {
			score += 2
		}
		if r.cat == "tools" && score > 0 {
			score = 1
		}
		if score > best {
			result, best = r.cat, score
		}
	}
	return result
}

//go:embed catalog.json
var snapshot []byte

var Bundled = func() []App {
	var list []App
	if err := json.Unmarshal(snapshot, &list); err != nil {
		panic(err)
	}
	return list
}()
