package crawler

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
)

const (
	pgBooks      = "https://www.gutenberg.org/cache/epub/feeds/pg_catalog.csv.gz"
	zimRoot      = "https://lb.download.kiwix.org/zim/"
	pieces       = "https://incompetech.com/music/royalty-free/pieces.json"
	scumm        = "https://www.scummvm.org/games/"
	sysinternals = "https://live.sysinternals.com/"
)

type zimCollection struct{ label, kind string }

var zimCatalogues = map[string]zimCollection{
	zimRoot + "ifixit/":       {"iFixit", "document"},
	zimRoot + "maps/":         {"Kiwix Maps", "dataset"},
	zimRoot + "vikidia/":      {"Vikidia", "document"},
	zimRoot + "ted/":          {"TED", "video"},
	zimRoot + "wikipedia/":    {"Wikipedia", "document"},
	zimRoot + "wiktionary/":   {"Wiktionary", "document"},
	zimRoot + "wikivoyage/":   {"Wikivoyage", "document"},
	zimRoot + "wikiquote/":    {"Wikiquote", "document"},
	zimRoot + "devdocs/":      {"DevDocs", "document"},
	zimRoot + "gutenberg/":    {"Project Gutenberg", "book"},
	zimRoot + "wikibooks/":    {"Wikibooks", "book"},
	zimRoot + "wikisource/":   {"Wikisource", "book"},
	zimRoot + "wikiversity/":  {"Wikiversity", "course"},
	zimRoot + "freecodecamp/": {"freeCodeCamp", "course"},
	zimRoot + "phet/":         {"PhET", "course"},
}

type downloadRule struct {
	label, kind string
	allowed     *regexp.Regexp
}

// Match only the publisher's own product and download path, even when
// installers are hosted separately from the product page.
var downloadCatalogues = map[string]downloadRule{
	"https://cdimage.deepin.com/releases/25.3.0/amd64/":           {"深度操作系统", "software", regexp.MustCompile(`^https://cdimage[.]deepin[.]com/releases/25[.]3[.]0/amd64/deepin-desktop-community-25[.]3[.]0-amd64[.]iso$`)},
	"https://repo.openeuler.org/openEuler-24.03-LTS/ISO/x86_64/":  {"openEuler", "software", regexp.MustCompile(`^https://repo[.]openeuler[.]org/openEuler-24[.]03-LTS/ISO/x86_64/openEuler-24[.]03-LTS-(?:netinst-)?x86_64-dvd[.]iso$`)},
	"https://repo.openeuler.org/openEuler-24.03-LTS/ISO/aarch64/": {"openEuler", "software", regexp.MustCompile(`^https://repo[.]openeuler[.]org/openEuler-24[.]03-LTS/ISO/aarch64/openEuler-24[.]03-LTS-(?:netinst-)?aarch64-dvd[.]iso$`)},
	"https://dl.rockylinux.org/pub/rocky/10/isos/x86_64/":         {"Rocky Linux", "software", regexp.MustCompile(`^https://dl[.]rockylinux[.]org/pub/rocky/10/isos/x86_64/Rocky-10-latest-x86_64-(?:minimal|dvd|boot)[.]iso$`)},
	"https://www.wireshark.org/download.html":                     {"Wireshark", "software", regexp.MustCompile(`^https://(?:[a-z0-9]+[.]){0,3}dl[.]wireshark[.]org/win64/Wireshark-[0-9]+[.][0-9]+[.][0-9]+-(?:x64|arm64)[.]exe$`)},
	"https://download.blender.org/demo/movies/ToS/":               {"Tears of Steel", "video", regexp.MustCompile(`^https://download[.]blender[.]org/demo/movies/ToS/tears_of_steel_1080p[.]webm[.]zip$`)},
	"https://download.blender.org/demo/movies/BBB/":               {"Big Buck Bunny", "video", regexp.MustCompile(`^https://download[.]blender[.]org/demo/movies/BBB/bbb_sunflower_1080p_30fps_normal[.]mp4[.]zip$`)},
	sysinternals:                          {"Microsoft Sysinternals", "software", regexp.MustCompile(`^https://live\.sysinternals\.com/[A-Za-z0-9_-]+\.exe$`)},
	"https://www.7-zip.org/download.html": {"7-Zip", "software", regexp.MustCompile(`^https://(?:github\.com/ip7z/7zip/releases/download/[0-9.]+|www\.7-zip\.org/a)/7z[0-9]+(?:-[a-z0-9_-]+)?\.(?:exe|msi|tar\.xz)$`)},
	"https://obsproject.com/download":     {"OBS Studio", "software", regexp.MustCompile(`(?i)^https://(?:cdn-fastly\.obsproject\.com/downloads|github\.com/obsproject/obs-studio/releases/download/[0-9.]+)/obs-studio-[a-z0-9_.-]+\.(?:exe|dmg|zip)$`)},
	"https://www.chiark.greenend.org.uk/~sgtatham/putty/latest.html": {"PuTTY", "software", regexp.MustCompile(`^https://the\.earth\.li/~sgtatham/putty/latest/w(?:32|64|a64)/[a-zA-Z0-9.-]+\.(?:msi|exe|zip)$`)},
	"https://www.sumatrapdfreader.org/download-free-pdf-viewer":      {"SumatraPDF", "software", regexp.MustCompile(`^https://www\.sumatrapdfreader\.org/dl/rel/[0-9.]+/SumatraPDF-[a-zA-Z0-9.-]+\.(?:exe|zip)$`)},
	"https://www.videolan.org/vlc/":                                  {"VLC", "software", regexp.MustCompile(`^https://get\.videolan\.org/vlc/[0-9.]+/(?:win32|win64|winarm64|macosx)/vlc-[0-9.]+-[a-z0-9-]+\.(?:exe|dmg)$`)},
	"https://download.blender.org/peach/bigbuckbunny_movies/":        {"Big Buck Bunny", "video", regexp.MustCompile(`^https://download\.blender\.org/peach/bigbuckbunny_movies/(?:BigBuckBunny|big_buck_bunny)_[a-z0-9_]+\.(?:mp4|m4v|mov|avi)\.zip$`)},
	scumm:                                   {"ScummVM", "game", regexp.MustCompile(`^https://downloads\.scummvm\.org/frs/extras/[A-Za-z0-9_.!()' -]+/[a-zA-Z0-9_.() -]+\.zip$`)},
	"https://supertuxkart.net/Download":     {"SuperTuxKart", "game", regexp.MustCompile(`^https://github\.com/supertuxkart/stk-code/releases/download/[0-9.]+/SuperTuxKart-[A-Za-z0-9_.-]+\.(?:exe|dmg|zip|apk|tar\.xz)$`)},
	"https://www.freeciv.org/download.html": {"Freeciv", "game", regexp.MustCompile(`^https://files\.freeciv\.org/packages/windows/Freeciv-[A-Za-z0-9_.-]+\.exe$`)},
}

func additionalPages() []string {
	pages := []string{twIndex, flatIndex, yale, standard, "https://api.github.com/repos/krahets/hello-algo/releases/latest", "https://api.github.com/repos/d2l-ai/d2l-zh/releases/latest", cbeta, stories + "zh/", aozora, fdroid, pgBooks, pieces, zimRoot + "ted/"}
	priority := len(pages)
	for raw := range zimCatalogues {
		if raw != zimRoot+"ted/" {
			pages = append(pages, raw)
		}
	}
	for raw := range publicIndexes {
		pages = append(pages, raw)
	}
	for raw := range downloadCatalogues {
		pages = append(pages, raw)
	}
	for raw := range worldIndexes {
		if raw != flatIndex && raw != yale && raw != standard && raw != cbeta && raw != stories+"zh/" {
			pages = append(pages, raw)
		}
	}
	slices.SortFunc(pages[priority:], func(a, b string) int {
		first, second := strings.Contains(a, "lang_exact=Chinese&") || strings.Contains(a, "&supportedlang=schinese"), strings.Contains(b, "lang_exact=Chinese&") || strings.Contains(b, "&supportedlang=schinese")
		if first != second {
			if first {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return pages
}

func (l *catalogue) downloads(base *url.URL, rule downloadRule, body []byte) error {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		href := a.AttrOr("href", "")
		if strings.Contains(href, "..") || strings.ContainsAny(href, "%?#\\") {
			return
		}
		u, err := base.Parse(href)
		if err != nil || u.Scheme != "https" || u.User != nil || !rule.allowed.MatchString("https://"+u.Host+u.Path) {
			return
		}
		name := path.Base(u.Path)
		title := rule.label + " · " + name
		if rule.label == "PuTTY" {
			title = "PuTTY · " + path.Base(path.Dir(u.Path)) + " · " + name
		}
		if base.String() == scumm {
			title = strings.Join(strings.Fields(a.Text()), " ")
			if !strings.Contains(title, "Freeware") || strings.Contains(title, "AddOn") {
				return
			}
		}
		l.add(base.String(), u.String(), title, rule.label, rule.kind)
	})
	return nil
}

var safeTrack = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9 _.,'!&()-]{0,150}\.mp3$`)

func (l *catalogue) tracks(body []byte) error {
	var tracks []struct{ Title, Filename, Length, ISRC string }
	if err := json.Unmarshal(body, &tracks); err != nil {
		return err
	}
	for _, t := range tracks {
		if t.Title == "" || !safeTrack.MatchString(t.Filename) || !strings.HasPrefix(t.ISRC, "USUAN") {
			continue
		}
		l.add("https://incompetech.com/music/royalty-free/music.html", "https://incompetech.com/music/royalty-free/mp3-royaltyfree/"+url.PathEscape(t.Filename), "Kevin MacLeod · "+t.Title, "Incompetech · CC BY 4.0 · "+t.ISRC+" · "+t.Length, "music")
	}
	return nil
}

var zimFile = regexp.MustCompile(`^([a-z0-9-]+)_([a-z]{2,3})_([a-zA-Z0-9_-]+)_([0-9]{4}-(?:0[1-9]|1[0-2]))\.zim$`)

func (l *catalogue) zims(raw string, c zimCollection, body []byte) error {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	// Multiple monthly builds of an edition often coexist. Keep the newest
	// link per edition, without confusing language, topic or size variants.
	latest := map[string]string{}
	doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		name := a.AttrOr("href", "")
		m := zimFile.FindStringSubmatch(name)
		if m == nil || m[1] != path.Base(raw) {
			return
		}
		key := strings.TrimSuffix(name, "_"+m[4]+".zim")
		if name > latest[key] {
			latest[key] = name
		}
	})
	var names []string
	for _, n := range latest {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, name := range names {
		m := zimFile.FindStringSubmatch(name)
		subject := strings.NewReplacer("-", " ", "_", " ").Replace(m[3])
		title := c.label + " · " + subject + " [" + m[2] + "]"
		desc := "Kiwix · " + name
		if m[1] == "ted" {
			desc += " · TED Talks Usage Policy"
		}
		before := len(l.items)
		l.add(raw, raw+name, title, desc, c.kind)
		if len(l.items) > before {
			l.language(m[2], "publisher_filename")
		}
	}
	return nil
}

func (l *catalogue) language(lang, source string) {
	if len(lang) != 2 && lang != "mul" {
		return
	}
	it := &l.items[len(l.items)-1]
	it.Meta.Languages = append(it.Meta.Languages, ingest.LanguageEvidence{Aspect: "resource", Language: lang, Source: source, Confidence: 95})
}

var bookNumber = regexp.MustCompile(`^[1-9][0-9]{0,6}$`)
var bookLanguage = regexp.MustCompile(`^[a-z]{2}$`)

const bookBatch = 240

// Read the machine-readable catalogue only. A cursor is a CSV byte boundary
// tied to a particular compressed manifest, never a page URL or a line count.
// Record boundaries may span quoted newlines. Don't build 80k candidates per run.
func (l *catalogue) books(body []byte, offset int, preferred string, batch int) error {
	z, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer z.Close()
	const limit = 48 << 20
	data, err := io.ReadAll(io.LimitReader(z, limit))
	if err != nil || len(data) >= limit || offset < 0 || offset >= len(data) {
		return fmt.Errorf("invalid ebook catalogue or offset")
	}
	r := csv.NewReader(bytes.NewReader(data[offset:]))
	r.FieldsPerRecord = 9
	if offset == 0 {
		h, e := r.Read()
		if e != nil || h[0] != "Text#" || h[1] != "Type" || h[3] != "Title" || h[4] != "Language" || h[5] != "Authors" {
			return fmt.Errorf("unknown ebook catalogue layout")
		}
	}
	for {
		row, e := r.Read()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		if !bookNumber.MatchString(row[0]) || row[1] != "Text" || strings.TrimSpace(row[3]) == "" {
			continue
		}
		// Once per manifest/language scan ahead in the local CSV. The
		// regular byte cursor stays at the batch boundary so no other book is lost.
		if l.nextOffset > 0 && !slices.ContainsFunc(strings.Split(row[4], ","), func(v string) bool { return strings.TrimSpace(v) == preferred }) {
			continue
		}
		page := "https://www.gutenberg.org/ebooks/" + row[0]
		n := len(l.items)
		l.add(page, page, strings.Join(strings.Fields(row[3]), " "), strings.TrimSuffix("Project Gutenberg #"+row[0]+" · "+row[5]+" · "+row[6], " · "), "book")
		if n == len(l.items) {
			continue
		}
		for _, code := range strings.Split(row[4], ",") {
			if lang := strings.TrimSpace(code); bookLanguage.MatchString(lang) {
				l.language(lang, "publisher_catalogue")
			}
		}
		if len(l.items) == batch {
			if pos := offset + int(r.InputOffset()); pos < len(data) {
				l.nextOffset = pos
			}
			if preferred == "" || l.nextOffset == 0 {
				return nil
			}
		} else if len(l.items) >= 3*bookBatch {
			return nil
		}
	}
}
