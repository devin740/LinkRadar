package crawler

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// Every catalogue has an explicit parser. Never pass directory links, API
// responses, package homepages or mirrors through the generic spider.
const (
	ocw        = "https://ocw.mit.edu/sitemap.xml"
	ocwBase    = "https://ocw.mit.edu/courses/"
	mapBucket  = "https://naturalearth.s3.amazonaws.com/"
	mapIndex   = mapBucket + "?list-type=2&prefix="
	films      = "https://download.blender.org/ED/"
	sintel     = "https://download.blender.org/demo/movies/"
	gameFiles  = "https://releases.wildfiregames.com/"
	soundtrack = "https://api.github.com/repos/0ad/0ad/contents/binaries/data/mods/public/audio/music"
	musicFiles = "https://raw.githubusercontent.com/0ad/0ad/master/binaries/data/mods/public/audio/music/"
	ubuntu     = "https://releases.ubuntu.com/"
	gnu        = "https://ftp.gnu.org/gnu/"
	cran       = "https://cran.r-project.org/src/contrib/PACKAGES.gz"
	rfcs       = "https://www.rfc-editor.org/rfc-index.txt"
	goDL       = "https://go.dev/dl/?mode=json"
	fedora     = "https://fedoraproject.org/releases.json"
	openStax   = "https://openstax.org/apps/cms/api/v2/pages/?type=books.Book&fields=title,book_state,high_resolution_pdf_url,license_text&limit=200"
	freeBSD    = "https://download.freebsd.org/releases/ISO-IMAGES/"
	openBSD    = "https://cdn.openbsd.org/pub/OpenBSD/"
)

func officialPages() []string {
	pages := []string{
		ubuntu + "24.04/", "https://cdimage.debian.org/debian-cd/current/amd64/iso-cd/",
		openStax, fedora, goDL, "https://dl-cdn.alpinelinux.org/alpine/latest-stable/releases/x86_64/",
		"https://geo.mirror.pkgbuild.com/iso/latest/", "https://cdn.kernel.org/pub/linux/kernel/v6.x/",
		"https://ffmpeg.org/releases/", cran, rfcs, gnu, freeBSD, openBSD,
		ocw, gameFiles, films, sintel, soundtrack,
		ocwBase + "6-006-introduction-to-algorithms-fall-2011/download/",
		ubuntu, ubuntu + "22.04/", ubuntu + "26.04/",
	}
	for _, scale := range []string{"10m", "50m", "110m"} {
		for _, layer := range []string{"cultural", "physical"} {
			pages = append(pages, mapIndex+scale+"_"+layer+"/")
		}
	}
	for _, p := range releasePages {
		pages = append(pages, p.page)
	}
	for _, arch := range []string{"amd64", "arm64", "armhf", "ppc64el", "riscv64", "s390x"} {
		for _, kind := range []string{"iso-cd", "iso-dvd"} {
			if arch == "amd64" && kind == "iso-cd" {
				continue
			}
			pages = append(pages, "https://cdimage.debian.org/debian-cd/current/"+arch+"/"+kind+"/")
		}
	}
	for _, arch := range []string{"x86", "aarch64", "armv7", "ppc64le", "s390x", "riscv64"} {
		pages = append(pages, "https://dl-cdn.alpinelinux.org/alpine/latest-stable/releases/"+arch+"/")
	}
	return concat(additionalPages(), pages, siteRoots)
}

// Only index entries meeting the exact parent-specific grammar become work.
// Store just the component, then validate again when consuming a saved cursor.
var editionsByRoot = map[string]*regexp.Regexp{
	mlRoot:  regexp.MustCompile(`^v[1-9][0-9]{0,3}/$`),
	ocw:     regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,170}$`),
	ubuntu:  regexp.MustCompile(`^(?:2[2-9]|[3-9][0-9])\.(?:04|10)/$`),
	gnu:     regexp.MustCompile(`^[a-z][a-z0-9_+-]{0,39}/$`),
	freeBSD: regexp.MustCompile(`^[1-9][0-9]\.[0-9]+/$`),
	openBSD: regexp.MustCompile(`^[0-9]{1,2}\.[0-9]/$`),
}

func childPage(parent, dir string) string {
	if parent == hkList && datasetID.MatchString(dir) {
		return hkShow + dir
	}
	if m := aclVolume.FindStringSubmatch(dir); m != nil && parent == aclRoot+"venues/"+m[1]+"/" {
		return aclVolumesRoot + dir
	}
	rule := editionsByRoot[parent]
	if rule == nil || !rule.MatchString(dir) {
		return ""
	}
	if parent == ocw {
		return ocwBase + dir + "/download/"
	}
	if parent == openBSD {
		return parent + dir + "amd64/"
	}
	return parent + dir
}

var directoryFiles = map[string]*regexp.Regexp{
	"releases.wildfiregames.com": regexp.MustCompile(`^0ad-[0-9.]+-(?:win(?:32|64)\.exe|x86_64\.AppImage|macos-(?:aarch64|x86_64)\.dmg|unix-(?:data|build)\.tar\.xz)$`),
	"releases.ubuntu.com":        regexp.MustCompile(`^ubuntu-[0-9.]+-(?:desktop|live-server|server)-[a-z0-9-]+\.iso$`),
	"cdimage.debian.org":         regexp.MustCompile(`^debian-(?:edu-|mac-)?[0-9.]+-[a-z0-9-]+-(?:netinst|DVD-[0-9]+)\.iso$`),
	"geo.mirror.pkgbuild.com":    regexp.MustCompile(`^archlinux-[0-9.]+-x86_64\.iso$`),
	"dl-cdn.alpinelinux.org":     regexp.MustCompile(`^alpine-(?:standard|extended|virt|xen)-[0-9.]+-[a-z0-9_]+\.iso$`),
	"download.freebsd.org":       regexp.MustCompile(`^FreeBSD-[0-9.]+-RELEASE-[A-Za-z0-9_-]+\.iso$`),
	"cdn.openbsd.org":            regexp.MustCompile(`^(?:install|cd)[0-9]+\.iso$`),
	"cdn.kernel.org":             regexp.MustCompile(`^linux-6\.[0-9.]+\.tar\.xz$`),
	"ffmpeg.org":                 regexp.MustCompile(`^ffmpeg-[0-9.]+\.tar\.xz$`),
	"ftp.gnu.org":                regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+_.-]*-[0-9][0-9.a-z-]*\.tar\.(?:xz|bz2|gz)$`),
}
var (
	courseArchive  = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,190}\.zip$`)
	mapArchive     = regexp.MustCompile(`^ne_(?:10|50|110)m_[A-Za-z0-9_-]+\.zip$`)
	filmArchive    = regexp.MustCompile(`^(?:ED_1024\.avi|ed3d_[a-zA-Z0-9_.-]+\.mkv(?:\.zip)?|elephantsdream-[0-9]+-h264-st-aac\.mov)$`)
	musicTrack     = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,100}\.ogg$`)
	goArchive      = regexp.MustCompile(`^go1\.[0-9.]+[.](?:src|(?:linux|darwin|windows|freebsd|openbsd|netbsd|aix|solaris|illumos|plan9|dragonfly)-[a-z0-9_-]+)\.(?:tar\.gz|zip|pkg|msi)$`)
	fedoraImage    = regexp.MustCompile(`^https://download\.fedoraproject\.org/pub/fedora/linux/releases/[0-9]+/[A-Za-z0-9_/-]+/Fedora-[A-Za-z0-9_.-]+\.iso$`)
	bookPage       = regexp.MustCompile(`^https://openstax\.org/(?:[a-z]{2}/)?details/books/[a-z0-9-]+$`)
	packageName    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9.]{1,90}$`)
	packageVersion = regexp.MustCompile(`^[0-9]+(?:[.-][0-9]+)+$`)
	packageLicense = regexp.MustCompile(`^(?:(?:A?GPL|LGPL)(?:-[23](?:\.1)?| \(>= [23](?:\.0|\.1)?\))?|MIT \+ file LICENSE|Apache License (?:2\.0|\(>= 2\))|BSD_[23]_clause \+ file LICENSE|MPL-2\.0|CC0)$`)
	rfcEntry       = regexp.MustCompile(`^([0-9]{4,5}) (.+?) \(Format: [A-Z, ]*PDF[A-Z, ]*\)`)
)

type catalogue struct {
	items      []ingest.Candidate
	dirs       []string
	seen       map[string]bool
	nextOffset int
	validEmpty bool // A well-formed publisher response explicitly reports zero records.
}

func (l *catalogue) add(page, uri, title, desc, kind string) {
	if l.seen[uri] || strings.Contains(uri, "..") || len(uri) > 550 {
		return
	}
	if parsed, err := linkid.Parse(uri); err != nil || (parsed.Provider != linkid.Direct && !linkid.IsLandingPage(parsed.Provider)) {
		return
	}
	if title == "" {
		title = path.Base(uri)
	}
	hint := "软件"
	switch kind {
	case "music":
		hint = "音乐"
	case "course":
		hint = "课程"
	case "video":
		hint = "电影"
	case "game", "pcgame", "mobilegame":
		hint = "游戏"
	case "dataset":
		hint = "数据集"
	case "book", "audiobook":
		hint = "书籍"
	case "paper":
		hint = "论文"
	case "document":
		hint = "文档"
	}
	l.seen[uri] = true
	l.items = append(l.items, ingest.Candidate{SourceID: "webcrawl", ItemKey: uri, PageURL: page, Title: title, Description: desc, SourceCategory: hint, Meta: ingest.Meta{UpstreamType: "release:" + kind}, Links: []ingest.CandidateLink{{URI: uri, Label: path.Base(uri)}}})
}

func readCatalogue(u *url.URL, body []byte) (catalogue, error) { return readCatalogueBatch(u, body, 0) }
func readCatalogueBatch(u *url.URL, body []byte, offset int) (catalogue, error) {
	l := catalogue{seen: make(map[string]bool)}
	raw := u.String()
	if id, ok := strings.CutPrefix(raw, hkShow); ok && datasetID.MatchString(id) {
		err := l.hongKongDetail(id, body)
		return l, err
	}
	if dir, ok := strings.CutPrefix(raw, aclVolumesRoot); ok && aclVolume.MatchString(dir) {
		err := l.aclPapers(strings.TrimSuffix(dir, "/"), body)
		return l, err
	}
	if strings.HasPrefix(raw, mlRoot) && editionsByRoot[mlRoot].MatchString(strings.TrimPrefix(raw, mlRoot)) {
		err := l.proceedings(raw, body)
		return l, err
	}
	if raw == twIndex {
		err := l.taiwan(body, offset)
		return l, err
	}
	if read := worldIndexes[raw]; read != nil {
		err := read(&l, body)
		return l, err
	}
	if raw == aozora || raw == fdroid {
		err := l.archive(raw, body, offset)
		return l, err
	}
	if read, ok := publicIndexes[raw]; ok {
		err := read(&l, body)
		return l, err
	}
	if raw == pgBooks {
		err := l.books(body, offset, "", bookBatch)
		return l, err
	}
	if raw == pieces {
		err := l.tracks(body)
		return l, err
	}
	if z, ok := zimCatalogues[raw]; ok {
		err := l.zims(raw, z, body)
		return l, err
	}
	if rule, ok := downloadCatalogues[raw]; ok {
		err := l.downloads(u, rule, body)
		return l, err
	}
	switch raw {
	case ocw:
		var index struct {
			Entries []string `xml:"sitemap>loc"`
		}
		if err := xml.Unmarshal(body, &index); err != nil {
			return l, err
		}
		for _, loc := range index.Entries {
			if !strings.HasPrefix(loc, ocwBase) || !strings.HasSuffix(loc, "/sitemap.xml") {
				continue
			}
			slug := strings.TrimSuffix(strings.TrimPrefix(loc, ocwBase), "/sitemap.xml")
			if childPage(ocw, slug) != "" && !l.seen[slug] && len(l.dirs) < 4000 {
				l.dirs = append(l.dirs, slug)
				l.seen[slug] = true
			}
		}
	case soundtrack:
		var files []struct {
			Name, Type string
			URL        string `json:"download_url"`
		}
		if err := json.Unmarshal(body, &files); err != nil {
			return l, err
		}
		for _, f := range files {
			if f.Type == "file" && musicTrack.MatchString(f.Name) && f.URL == musicFiles+f.Name {
				l.add("https://play0ad.com/media/music/", f.URL, "0 A.D. · "+strings.ReplaceAll(strings.TrimSuffix(f.Name, ".ogg"), "_", " "), "Wildfire Games · CC BY-SA 3.0", "music")
			}
		}
	case cran:
		z, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return l, err
		}
		defer z.Close()
		data, err := io.ReadAll(io.LimitReader(z, 32<<20))
		if err != nil || len(data) >= 32<<20 {
			return l, fmt.Errorf("invalid package manifest")
		}
		for _, record := range bytes.Split(data, []byte("\n\n")) {
			var pkg, v, lic string
			for _, b := range bytes.Split(record, []byte("\n")) {
				key, val, _ := strings.Cut(string(b), ": ")
				switch key {
				case "Package":
					pkg = val
				case "Version":
					v = val
				case "License":
					lic = val
				case "License_is_FOSS":
					if val == "no" {
						lic = ""
					}
				}
			}
			if packageName.MatchString(pkg) && packageVersion.MatchString(v) && packageLicense.MatchString(lic) {
				l.add("https://cran.r-project.org/package="+pkg, strings.TrimSuffix(cran, "PACKAGES.gz")+pkg+"_"+v+".tar.gz", "R · "+pkg+" "+v, "CRAN · "+lic, "sourcecode")
			}
		}
	case rfcs:
		for _, p := range strings.Split(string(body), "\n\n") {
			s := strings.Join(strings.Fields(p), " ")
			if len(s) > 1600 {
				continue
			}
			if m := rfcEntry.FindStringSubmatch(s); m != nil && !strings.Contains(m[2], "Not Issued") {
				n, _ := strconv.Atoi(m[1])
				id := strconv.Itoa(n)
				title, _, _ := strings.Cut(m[2], ". ")
				l.add("https://www.rfc-editor.org/info/rfc"+id, "https://www.rfc-editor.org/rfc/rfc"+id+".pdf", "RFC "+id+" · "+title, "RFC Editor · PDF", "document")
			}
		}
		slices.Reverse(l.items)
	case goDL:
		var entries []struct {
			Stable bool
			Files  []struct{ Filename string }
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return l, err
		}
		for _, r := range entries {
			if !r.Stable {
				continue
			}
			for _, f := range r.Files {
				if goArchive.MatchString(f.Filename) {
					l.add(raw, "https://dl.google.com/go/"+f.Filename, "", "Go SDK", "software")
				}
			}
			// Keep all platforms of the newest stable release.
			if len(l.items) > 0 {
				break
			}
		}
	case fedora:
		var entries []struct{ Link, Version string }
		if err := json.Unmarshal(body, &entries); err != nil {
			return l, err
		}
		for _, r := range entries {
			if fedoraImage.MatchString(r.Link) {
				l.add(raw, r.Link, "", "Fedora Linux", "software")
			}
		}
	case openStax:
		var books struct {
			Items []struct {
				Title string
				State string `json:"book_state"`
				PDF   string `json:"high_resolution_pdf_url"`
				Meta  struct {
					Page string `json:"html_url"`
				}
			}
		}
		if err := json.Unmarshal(body, &books); err != nil {
			return l, err
		}
		for _, b := range books.Items {
			if b.State == "live" && b.Title != "" && bookPage.MatchString(b.Meta.Page) && linkid.PublisherPDF(b.PDF) && strings.HasPrefix(b.PDF, "https://assets.openstax.org/") {
				l.add(b.Meta.Page, b.PDF, b.Title, "OpenStax · PDF", "book")
			}
		}
	default:
		if strings.HasPrefix(raw, mapIndex) {
			var files struct {
				Keys []string `xml:"Contents>Key"`
			}
			if err := xml.Unmarshal(body, &files); err != nil {
				return l, err
			}
			prefix := strings.TrimPrefix(raw, mapIndex)
			for _, key := range files.Keys {
				file, ok := strings.CutPrefix(key, prefix)
				if !ok || !mapArchive.MatchString(file) {
					continue
				}
				l.add("https://www.naturalearthdata.com/downloads/", mapBucket+key, "Natural Earth · "+strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(file, "ne_"), ".zip"), "_", " "), "Natural Earth · Public domain", "dataset")
			}
			break
		}
		if releasePath[u.Host] != nil {
			l.items = releaseCandidates(u, body)
			break
		}
		doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
		if err != nil {
			return l, err
		}
		if strings.HasPrefix(raw, ocwBase) {
			base := strings.TrimSuffix(raw, "download/")
			name := strings.Split(doc.Find("title").First().Text(), " | ")
			title := strings.ReplaceAll(path.Base(base), "-", " ")
			if len(name) >= 3 {
				title = name[1]
			}
			info := "MIT OpenCourseWare · " + path.Base(base)
			// Use declared levels; department or difficulty alone cannot distinguish a graduate class.
			for _, level := range []string{"Undergraduate", "Graduate"} {
				if doc.Find("a[href='/search/?l="+level+"']").Length() > 0 {
					info += " · " + level
				}
			}
			doc.Find(".download-course-container a.download-file[href]").Each(func(_ int, a *goquery.Selection) {
				link := a.AttrOr("href", "")
				if file, ok := strings.CutPrefix(link, base); ok && courseArchive.MatchString(file) {
					l.add(raw, link, "MIT OpenCourseWare · "+title, info, "course")
				}
			})
			break
		}
		if isSiteRoot[raw] {
			l.rootDownloads(u, doc)
			break
		}
		rule := directoryFiles[u.Host]
		doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
			name := a.AttrOr("href", "")
			if len(name) > 200 {
				return
			}
			if editionsByRoot[raw] != nil {
				if childPage(raw, name) != "" && !l.seen[name] && len(l.dirs) < 600 {
					l.dirs = append(l.dirs, name)
					l.seen[name] = true
				}
				return
			}
			if raw == films && filmArchive.MatchString(name) {
				l.add(raw, raw+name, "Elephants Dream · "+name, "Blender Foundation · CC BY", "video")
				return
			}
			if raw == sintel && name == "Sintel.2010.1080p.mkv.zip" {
				l.add(raw, raw+name, "Sintel (2010) 1080p", "Blender Foundation · CC BY 3.0", "video")
				return
			}
			if rule == nil || !rule.MatchString(name) {
				return
			}
			title, kind := name, "software"
			switch u.Host {
			case "releases.wildfiregames.com":
				kind = "game"
				title = "0 A.D. · " + name
			case "cdn.openbsd.org":
				title = "OpenBSD amd64 · " + name
			case "ftp.gnu.org", "cdn.kernel.org", "ffmpeg.org":
				kind = "sourcecode"
			}
			l.add(raw, raw+name, title, "", kind)
		})
		slices.Reverse(l.items)
	}
	return l, nil
}
