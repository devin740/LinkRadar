package crawler

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

const (
	cbRoot  = "https://cbdata.dila.edu.tw/stable/download/"
	cbeta   = cbRoot + "all-works.json"
	aozora  = "https://www.aozora.gr.jp/index_pages/list_person_all_extended_utf8.zip"
	fdroid  = "https://f-droid.org/repo/index.jar"
	stories = "https://www.storybookscanada.ca/stories/"
	voices  = "https://librivox.org/api/feed/audiobooks/?format=json&limit=500&offset="
	pairs   = "https://www.manythings.org/anki/"
)

// Only machine-readable indexes and fixed release directories. Neither
// externally supplied API URLs nor HTML links determine future crawl targets.
var worldIndexes = worldPages()

func worldPages() map[string]func(*catalogue, []byte) error {
	m := map[string]func(*catalogue, []byte) error{cbeta: (*catalogue).sutras}
	const security = "https://www.unicode.org/Public/security/latest/"
	const ucd = "https://www.unicode.org/Public/UCD/latest/ucd/"
	m[security] = directory(security, "", "Unicode UTS #39", "dataset", regexp.MustCompile(`^uts39-data-[0-9]+[.][0-9]+[.][0-9]+[.]zip$`))
	m[ucd] = directory(ucd, "", "Unicode", "dataset", regexp.MustCompile(`^(?:UCD|Unihan)[.]zip$`))
	addPaperFeeds(m)
	addFreeCatalogues(m)
	addLearningPages(m)
	addOpenCollections(m)
	for i := 0; i < 110; i++ {
		m[steamPage(i, false)] = steamGames(false)
		if i < 30 {
			m[steamPage(i, true)] = steamGames(true)
		}
	}
	// Bound each feed and interleave languages so the Chinese corpus does not
	// sit behind every page of larger collections on a fresh installation.
	for lang, pages := range map[string]int{"Chinese": 4, "Japanese": 1, "Thai": 1, "Korean": 1, "German": 1, "Italian": 1, "Vietnamese": 2, "Indonesian": 1, "Hindi": 1, "Turkish": 1, "Arabic": 4, "Portuguese": 4, "Russian": 4, "Spanish": 4, "French": 4} {
		for i := 0; i < pages; i++ {
			raw := reportPage(lang, i)
			m[raw] = func(l *catalogue, b []byte) error { return l.reports(b, lang, raw) }
		}
	}
	for i := 0; i <= 20000; i += 500 {
		m[voices+strconv.Itoa(i)] = (*catalogue).recordings
	}
	for _, lang := range strings.Fields("zh en fr am ar bn de it ja ko fa pl pt pa so es sw tl tr uk ur") {
		m[stories+lang+"/"] = func(l *catalogue, b []byte) error { return l.storybooks(lang, b) }
	}
	for _, locale := range strings.Fields("zh-cn zh-tw es fr ja ko pt-br it en") {
		raw := "https://docs.python.org/" + locale + "/3/archives/"
		if locale == "en" {
			raw = "https://docs.python.org/3/archives/"
		}
		m[raw] = directory(raw, locale[:2], "Python "+locale, "document", pythonManual)
	}
	for _, e := range editions {
		raw := "https://downloads.tatoeba.org/exports/per_language/" + e.iso3 + "/"
		m[raw] = directory(raw, e.code, "Tatoeba · "+e.name, "dataset", regexp.MustCompile("^"+e.iso3+`_sentences(?:_CC0|_with_audio)?\.tsv\.bz2$`))
		for _, proj := range []string{"wiki", "wikibooks", "wikisource", "wiktionary"} {
			key := e.code + proj
			raw := "https://dumps.wikimedia.org/" + key + "/latest/"
			m[raw] = directory(raw, e.code, "Wikimedia · "+key, "dataset", regexp.MustCompile("^"+key+`-latest-pages-articles\.xml\.bz2$`))
		}
	}
	m[pairs] = directory(pairs, "", "Tatoeba · ManyThings", "dataset", sentencePair)
	m[hkList] = (*catalogue).hongKongList
	for _, p := range portals {
		for i := 0; i < p.pages; i++ {
			raw := fmt.Sprintf("https://%s/api/3/action/package_search?rows=1000&start=%d&sort=name%%20asc&fq=num_resources%%3A%%5B1%%20TO%%20%%2A%%5D&fl=id,name,title,license_id,state", p.api, i*1000)
			m[raw] = p.read
		}
	}
	return m
}

var (
	pythonManual = regexp.MustCompile(`^python-3\.[0-9]+-docs-html\.zip$`)
	workID       = regexp.MustCompile(`^([A-Z]{1,2})[0-9]{4}[a-zA-Z]?$`)
	storyID      = regexp.MustCompile(`^[0-9]{4}$`)
)

func (l *catalogue) localized(page, link, title, desc, kind, lang string) {
	if strings.TrimSpace(title) == "" {
		return
	}
	n := len(l.items)
	l.add(page, link, strings.Join(strings.Fields(title), " "), desc, kind)
	if len(l.items) > n && lang != "" {
		l.language(lang, "publisher_catalogue")
	}
}
func directory(raw, lang, label, kind string, pattern *regexp.Regexp) func(*catalogue, []byte) error {
	return func(l *catalogue, b []byte) error {
		doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
		if err != nil {
			return err
		}
		doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
			name := a.AttrOr("href", "")
			if !pattern.MatchString(name) {
				return
			}
			code := lang
			if raw == pairs {
				code = pairedLanguage(name)
				if len(code) != 2 {
					return
				}
			}
			n := len(l.items)
			l.localized(raw, raw+name, label+" · "+name, "", kind, code)
			if raw == pairs && len(l.items) > n && code != "en" {
				l.language("en", "publisher_filename")
			}
		})
		return nil
	}
}
func (l *catalogue) sutras(b []byte) error {
	var works []struct{ Work, Title string }
	if err := json.Unmarshal(b, &works); err != nil {
		return err
	}
	for _, w := range works {
		match := workID.FindStringSubmatch(w.Work)
		if match == nil {
			continue
		}
		l.localized(cbeta, cbRoot+"epub/"+match[1]+"/"+w.Work+".epub", w.Title+" · "+w.Work, "CBETA 漢文電子佛典 · EPUB", "book", "zh")
	}
	return nil
}
func (l *catalogue) storybooks(lang string, b []byte) error {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	doc.Find("a[href] h3.card-title").Each(func(_ int, h *goquery.Selection) {
		href := h.Parent().AttrOr("href", "")
		id := strings.TrimSuffix(strings.TrimPrefix(href, "/stories/"+lang+"/"), "/")
		if !storyID.MatchString(id) || href != "/stories/"+lang+"/"+id+"/" {
			return
		}
		l.localized(stories+lang+"/"+id+"/", "https://www.storybookscanada.ca/pdf/"+lang+"/"+lang+"-"+id+"_read.pdf", h.Text(), "Storybooks Canada · "+lang+" · "+id, "book", lang)
	})
	return nil
}

var spoken = map[string]string{"Chinese": "zh", "Vietnamese": "vi", "Mandarin Chinese": "zh", "Cantonese Chinese": "zh", "English": "en", "German": "de", "Spanish": "es", "French": "fr", "Dutch": "nl", "Japanese": "ja", "Korean": "ko", "Portuguese": "pt", "Italian": "it", "Russian": "ru", "Arabic": "ar", "Polish": "pl", "Greek": "el", "Finnish": "fi", "Swedish": "sv", "Danish": "da", "Latin": "la", "Hungarian": "hu", "Ukrainian": "uk", "Turkish": "tr", "Hebrew": "he", "Esperanto": "eo", "Hindi": "hi", "Norwegian": "no", "Romanian": "ro", "Czech": "cs", "Thai": "th", "Indonesian": "id", "Catalan": "ca"}

func (l *catalogue) recordings(b []byte) error {
	var j struct {
		Books []struct {
			Title, Language, Totaltime string
			Page                       string `json:"url_librivox"`
			Zip                        string `json:"url_zip_file"`
			Authors                    []struct {
				First string `json:"first_name"`
				Last  string `json:"last_name"`
			}
		}
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	for _, v := range j.Books {
		if !strings.HasPrefix(v.Page, "https://librivox.org/") || v.Zip == "" {
			continue
		}
		var author string
		if len(v.Authors) > 0 {
			author = strings.TrimSpace(v.Authors[0].First + " " + v.Authors[0].Last)
		}
		l.localized(v.Page, v.Page, v.Title, strings.Join([]string{"LibriVox", v.Language, author, v.Totaltime}, " · "), "audiobook", spoken[v.Language])
	}
	return nil
}

// CKAN hosts have different catalogue and public record paths. Keep only
// entries with downloads. Do not infer file languages from a translated UI.
type portal struct {
	api, detail string
	pages       int
}

const (
	hkAPI  = "data.gov.hk/tc-data"
	hkList = "https://" + hkAPI + "/api/3/action/package_list"
	hkShow = "https://" + hkAPI + "/api/3/action/package_show?id="
)

var hkPortal = portal{api: hkAPI, detail: hkAPI + "/dataset/"}

var portals = []portal{
	{"data.gov.au/data", "data.gov.au/data/dataset/", 6},
	{"data.gov.lv/dati", "data.gov.lv/dati/dataset/", 2},
	{"data.gov.mk", "data.gov.mk/dataset/", 1},
	{"data.gov.ua", "data.gov.ua/dataset/", 4},
}
var datasetID = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,160}$`)

type portalRecord struct {
	Name, Title, State string
	Private            bool
	License            string `json:"license_id"`
	Resources          []struct {
		State, URL, InLanguage string
	}
}

// DATA.GOV.HK accepts package_list and package_show, but not package_search.
// Keep only IDs. childPage validates them again on every cursor read.
func (l *catalogue) hongKongList(b []byte) error {
	var j struct {
		Success bool
		Result  []string
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	if !j.Success || j.Result == nil {
		return fmt.Errorf("missing dataset list")
	}
	for _, id := range j.Result {
		if datasetID.MatchString(id) && !l.seen[id] {
			l.dirs = append(l.dirs, id)
			l.seen[id] = true
			if len(l.dirs) == 8192 {
				break
			}
		}
	}
	l.validEmpty = len(j.Result) == 0
	return nil
}

func (l *catalogue) hongKongDetail(id string, b []byte) error {
	var j struct {
		Success bool
		Result  portalRecord
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	if !j.Success || j.Result.Name != id {
		return fmt.Errorf("missing or mismatched dataset")
	}
	// A valid detail response can describe a withdrawn or empty dataset.
	l.validEmpty = true
	for _, file := range j.Result.Resources {
		if file.State == "active" && strings.TrimSpace(file.URL) != "" {
			hkPortal.add(l, j.Result)
			break
		}
	}
	return nil
}

func (p portal) read(l *catalogue, b []byte) error {
	var j struct {
		Success bool
		Result  struct{ Results []portalRecord }
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	if !j.Success {
		return fmt.Errorf("catalogue unavailable")
	}
	for _, r := range j.Result.Results {
		p.add(l, r)
	}
	return nil
}

func (p portal) add(l *catalogue, r portalRecord) {
	if !datasetID.MatchString(r.Name) || r.State != "active" || r.Private {
		return
	}
	switch strings.ToLower(r.License) {
	case "cc0-1.0", "cc-by-4.0", "cc-by-4", "cc-zero-1.0", "cc-zero", "cc-by", "cc-by-sa-4.0", "odc-uy":
	case "":
		if p.api != hkAPI {
			return
		}
	default:
		return
	}
	page := "https://" + p.detail + r.Name
	before := len(l.items)
	l.localized(page, page, r.Title, r.License, "dataset", "")
	if len(l.items) > before {
		l.items[before].Meta.Languages = []ingest.LanguageEvidence{{Aspect: "catalog", Source: "dataset_catalogue", Language: "und", Confidence: 95}}
		if p.api == hkAPI {
			seen := map[string]bool{}
			for _, file := range r.Resources {
				if file.State != "active" || strings.TrimSpace(file.URL) == "" {
					continue
				}
				for _, tag := range strings.Split(file.InLanguage, ",") {
					var lang string
					switch strings.ToLower(strings.TrimSpace(tag)) {
					case "zh", "zh-hans", "zh-hant", "zh-cn", "zh-hk", "zh-tw", "tc", "sc":
						lang = "zh"
					case "en", "en-hk", "en-us", "en-gb":
						lang = "en"
					default:
						continue
					}
					if !seen[lang] {
						l.language(lang, "publisher_catalogue")
						seen[lang] = true
					}
				}
			}
		}
	}
}

// Read only a fixed member, in memory. Resume at CSV/XML record boundaries
// within the exact compressed file bound to the cursor by readPublisher.
func (l *catalogue) archive(raw string, body []byte, offset int) error {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return err
	}
	member := "list_person_all_extended_utf8.csv"
	if raw == fdroid {
		member = "index.xml"
	}
	for _, f := range z.File {
		if f.Name != member {
			continue
		}
		if f.UncompressedSize64 > 36<<20 || offset < 0 || uint64(offset) >= f.UncompressedSize64 {
			return fmt.Errorf("invalid catalogue size or offset")
		}
		file, err := f.Open()
		if err != nil {
			return err
		}
		defer file.Close()
		if _, err = io.CopyN(io.Discard, file, int64(offset)); err != nil {
			return err
		}
		if raw == fdroid {
			return l.android(file, offset)
		}
		return l.japanese(file, offset)
	}
	return fmt.Errorf("missing catalogue member")
}

var jpText = regexp.MustCompile(`^https://www\.aozora\.gr\.jp/cards/([0-9]+)/files/([0-9]+)_[a-z0-9_]+\.zip$`)

func (l *catalogue) japanese(file io.Reader, offset int) error {
	r := csv.NewReader(file)
	if offset == 0 {
		h, err := r.Read()
		if err != nil || len(h) < 46 || h[10] != "作品著作権フラグ" || h[45] != "テキストファイルURL" {
			return fmt.Errorf("unknown book catalogue")
		}
	}
	for {
		start := r.InputOffset()
		row, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(row) < 46 || row[10] != "なし" {
			continue
		}
		m := jpText.FindStringSubmatch(row[45])
		if m == nil || strings.TrimLeft(row[0], "0") != m[2] || row[13] != "https://www.aozora.gr.jp/cards/"+m[1]+"/card"+m[2]+".html" {
			continue
		}
		if len(l.items) >= 240 {
			l.nextOffset = offset + int(start)
			return nil
		}
		l.localized(row[13], row[45], row[1], "青空文庫 · "+row[15]+" "+row[16], "book", "ja")
	}
}

var packageID = regexp.MustCompile(`^[A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)+$`)

func (l *catalogue) android(file io.Reader, offset int) error {
	if offset > 0 {
		const root = "<fdroid>"
		file = io.MultiReader(strings.NewReader(root), file)
		offset -= len(root)
	}
	dec := xml.NewDecoder(file)
	for {
		// The cursor points at the start of the next complete application.
		start := dec.InputOffset()
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		el, ok := token.(xml.StartElement)
		if !ok || el.Name.Local != "application" {
			continue
		}
		if len(l.items) >= 240 {
			l.nextOffset = offset + int(start)
			return nil
		}
		var app struct {
			ID         string `xml:"id"`
			Name       string `xml:"name"`
			Summary    string `xml:"summary"`
			Categories string `xml:"categories"`
			Version    string `xml:"marketvercode"`
			Packages   []struct {
				Code string `xml:"versioncode"`
				File string `xml:"apkname"`
			} `xml:"package"`
		}
		if err := dec.DecodeElement(&app, &el); err != nil {
			return err
		}
		if !packageID.MatchString(app.ID) || !validVersion.MatchString(app.Version) {
			continue
		}
		for _, pkg := range app.Packages {
			if pkg.Code != app.Version || pkg.File != app.ID+"_"+pkg.Code+".apk" {
				continue
			}
			kind := "software"
			for _, c := range strings.Split(app.Categories, ",") {
				if strings.HasSuffix(c, " Game") || c == "Games" {
					kind = "mobilegame"
				}
			}
			l.localized("https://f-droid.org/packages/"+app.ID+"/", "https://f-droid.org/repo/"+pkg.File, app.Name, "F-Droid · "+app.Summary, kind, "")
			break
		}
	}
}

var validVersion = regexp.MustCompile(`^[0-9]{1,12}$`)

func reportPage(lang string, index int) string {
	return "https://search.worldbank.org/api/v3/wds?format=json&lang_exact=" + lang + "&rows=500&os=" + strconv.Itoa(index*500) + "&fl=display_title,pdfurl,lang,docdt,docna"
}

func (l *catalogue) reports(body []byte, lang, raw string) error {
	var response struct{ Documents map[string]json.RawMessage }
	if err := json.Unmarshal(body, &response); err != nil {
		return err
	}
	// JSON objects have no stable iteration order. Offsets must always address
	// the same record for a cached manifest, even after a worker restart.
	keys := make([]string, 0, len(response.Documents))
	for k := range response.Documents {
		if strings.HasPrefix(k, "D") {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		var record struct {
			Lang, PDFURL, Docdt string
			Docna               map[string]struct{ Docna string }
		}
		if json.Unmarshal(response.Documents[k], &record) != nil || record.Lang != lang {
			continue
		}
		pdf := strings.Replace(record.PDFURL, "http://", "https://", 1)
		if !strings.HasPrefix(pdf, "https://documents.worldbank.org/curated/") || !linkid.PublisherPDF(pdf) {
			continue
		}
		title := html.UnescapeString(record.Docna["0"].Docna)
		desc := "World Bank · " + lang
		if len(record.Docdt) >= 10 {
			desc += " · " + record.Docdt[:10]
		}
		l.localized(raw, pdf, title, desc, "document", spoken[lang])
	}
	return nil
}
