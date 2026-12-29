package crawler

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/linkid"
)

const (
	mlRoot    = "https://proceedings.mlr.press/"
	aclRoot   = "https://aclanthology.org/"
	halFeed   = "https://api.archives-ouvertes.fr/search/?q=docType_s:ART%20AND%20submitType_s:file&fl=halId_s,title_s,language_s,producedDateY_i&rows=100&sort=submittedDate_tdate%20desc&wt=json"
	arxivRoot = "https://rss.arxiv.org/rss/"
)

var paperLanguages = map[string]string{"chi": "zh", "eng": "en", "fre": "fr", "ger": "de", "ita": "it", "spa": "es", "por": "pt", "jpn": "ja", "kor": "ko", "rus": "ru", "tha": "th"}

func rawLanguage(query string) string {
	_, tail, _ := strings.Cut(query, "LANG:")
	code, _, _ := strings.Cut(tail, " ")
	return code
}

func pmcFeed(lang string, year int) string {
	query := "OPEN_ACCESS:y%20AND%20HAS_PDF:y%20AND%20LANG:" + lang
	if year > 0 {
		query += fmt.Sprintf("%%20AND%%20PUB_YEAR:%d", year)
	}
	size := 500
	if lang == "chi" {
		size = 1000
	}
	return fmt.Sprintf("https://www.ebi.ac.uk/europepmc/webservices/rest/search?query=%s&format=json&pageSize=%d", query, size)
}

func addPaperFeeds(m map[string]func(*catalogue, []byte) error) {
	for _, subject := range strings.Fields("cs.AI cs.CL cs.CV cs.LG cs.CR cs.SE cs.RO cs.DS cs.HC cs.IR cs.NE cs.DB cs.SY cs.IT cs.AR cs.CC cs.CE cs.CG cs.CY cs.DC cs.DL cs.DM cs.ET cs.FL cs.GL cs.GR cs.GT cs.LO cs.MA cs.MM cs.MS cs.NA cs.NI cs.OH cs.OS cs.PF cs.PL cs.SC cs.SD cs.SI math stat physics astro-ph cond-mat gr-qc hep-ex hep-lat hep-ph hep-th math-ph nlin nucl-ex nucl-th quant-ph q-bio q-fin econ eess") {
		m[arxivRoot+subject] = (*catalogue).arxiv
	}
	for code, lang := range paperLanguages {
		m[pmcFeed(code, 0)] = pmcPapers(lang)
		// Bound archive probes to one window per language and year. The
		// rolling feeds remain independent of slow historical backfills.
		start := 2019
		if code == "chi" {
			start = 1990
		}
		for year := time.Now().UTC().Year(); year >= start; year-- {
			m[pmcFeed(code, year)] = pmcPapers(lang)
		}
	}
	m[halFeed] = (*catalogue).hal
	m[mlRoot] = (*catalogue).volumes
	for _, venue := range strings.Fields("acl emnlp naacl eacl aacl coling conll tacl findings lrec ijcnlp cl iwpt semeval wmt eamt sigdial inlg starsem") {
		m[aclRoot+"venues/"+venue+"/"] = aclVolumes(venue)
	}
	for _, lang := range paperLanguages {
		m[halByLanguage(lang)] = (*catalogue).hal
	}
}

// Paper links lead to publisher records, not guessed PDF paths. The provider
// must match the strict identifier grammar even if a feed supplies another URL.
func (l *catalogue) paper(provider, page, title, details, lang string) {
	id, err := linkid.Parse(page)
	if err != nil || id.Provider != provider || page != id.Canonical || strings.ContainsRune(title+details, 0) || len(title) > 2000 || len(details) > 1500 {
		return
	}
	l.localized(page, page, title, strings.TrimSuffix(linkid.ProviderNames[provider]+" · "+details, " · "), "paper", lang)
}

func (l *catalogue) arxiv(b []byte) error {
	var feed struct {
		XMLName xml.Name `xml:"rss"`
		Title   string   `xml:"channel>title"`
		Items   []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			Creator string `xml:"creator"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return err
	}
	l.validEmpty = len(feed.Items) == 0 && strings.Contains(feed.Title, "arXiv")
	for _, r := range feed.Items {
		l.paper("arxiv", r.Link, r.Title, r.Creator, "")
	}
	return nil
}

func pmcPapers(lang string) func(*catalogue, []byte) error {
	return func(l *catalogue, b []byte) error {
		var data struct {
			HitCount   *int
			Request    struct{ QueryString string }
			ResultList struct {
				Result []struct{ PMCID, Title, JournalTitle, PubYear, DOI, IsOpenAccess, HasPDF, InEPMC string }
			}
		}
		if err := json.Unmarshal(b, &data); err != nil {
			return err
		}
		if paperLanguages[rawLanguage(data.Request.QueryString)] != lang {
			return fmt.Errorf("unexpected Europe PMC language")
		}
		l.validEmpty = data.HitCount != nil && *data.HitCount == 0 && len(data.ResultList.Result) == 0
		for _, r := range data.ResultList.Result {
			if r.IsOpenAccess != "Y" || r.HasPDF != "Y" || r.InEPMC != "Y" {
				continue
			}
			details := strings.TrimSpace(r.JournalTitle + " " + r.PubYear)
			if r.DOI != "" {
				details += " · DOI " + r.DOI
			}
			l.paper("europepmc", "https://europepmc.org/articles/"+r.PMCID, html.UnescapeString(r.Title), details, lang)
		}
		return nil
	}
}

func (l *catalogue) hal(b []byte) error {
	var data struct {
		Response struct {
			NumFound *int
			Docs     []struct {
				ID        string   `json:"halId_s"`
				Titles    []string `json:"title_s"`
				Languages []string `json:"language_s"`
			}
		}
	}
	if err := json.Unmarshal(b, &data); err != nil {
		return err
	}
	l.validEmpty = data.Response.NumFound != nil && *data.Response.NumFound == 0 && len(data.Response.Docs) == 0
	for _, r := range data.Response.Docs {
		lang := ""
		if len(r.Languages) == 1 && bookLanguage.MatchString(r.Languages[0]) {
			lang = r.Languages[0]
		}
		if len(r.Titles) > 0 {
			l.paper("hal", "https://hal.science/"+r.ID, r.Titles[0], r.ID, lang)
		}
	}
	return nil
}

func (l *catalogue) volumes(b []byte) error {
	d, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	d.Find("li a[href]").Each(func(_ int, a *goquery.Selection) {
		dir := strings.TrimSuffix(a.AttrOr("href", ""), "/") + "/"
		if childPage(mlRoot, dir) != "" && !slices.Contains(l.dirs, dir) && len(l.dirs) < 500 {
			l.dirs = append(l.dirs, dir)
		}
	})
	return nil
}

func (l *catalogue) proceedings(raw string, b []byte) error {
	d, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	d.Find(".paper").Each(func(_ int, r *goquery.Selection) {
		page := r.Find(".links a[href$='.html']").First().AttrOr("href", "")
		if strings.HasPrefix(page, raw) && r.Find(".links a[href$='.pdf']").Length() > 0 {
			l.paper("pmlr", page, r.Find(".title").Text(), r.Find(".authors").Text(), "")
		}
	})
	return nil
}

func (l *catalogue) aclPapers(volume string, b []byte) error {
	d, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	d.Find("strong a[href]").Each(func(_ int, a *goquery.Selection) {
		slug := strings.TrimPrefix(a.AttrOr("href", ""), "/")
		if strings.HasPrefix(slug, volume+".") && a.Closest(".d-sm-flex").Find("a[href]").FilterFunction(func(_ int, link *goquery.Selection) bool {
			return link.AttrOr("href", "") == aclRoot+strings.TrimSuffix(slug, "/")+".pdf"
		}).Length() > 0 {
			l.paper("acl", aclRoot+slug, a.Text(), volume, "")
		}
	})
	return nil
}

func halByLanguage(lang string) string {
	return "https://api.archives-ouvertes.fr/search/?q=docType_s:ART%20AND%20submitType_s:file%20AND%20language_s:" + lang + "&fl=halId_s,title_s,language_s&rows=500&sort=submittedDate_tdate%20desc&wt=json"
}

const aclVolumesRoot = aclRoot + "volumes/"

var aclVolume = regexp.MustCompile(`^20[0-9]{2}[.]([a-z]+)-(?:long|short|main|[1-9]|acl|emnlp|naacl|eacl|aacl)/$`)

func aclVolumes(venue string) func(*catalogue, []byte) error {
	return func(l *catalogue, b []byte) error {
		d, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
		if err != nil {
			return err
		}
		d.Find("a[href^='/volumes/']").Each(func(_ int, a *goquery.Selection) {
			dir := strings.TrimPrefix(a.AttrOr("href", ""), "/volumes/")
			if m := aclVolume.FindStringSubmatch(dir); m != nil && m[1] == venue && !slices.Contains(l.dirs, dir) && len(l.dirs) < 100 {
				l.dirs = append(l.dirs, dir)
			}
		})
		return nil
	}
}
