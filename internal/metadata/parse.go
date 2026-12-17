package metadata

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/linkid"
)

type Document struct {
	Key, Title, Byline, Page, Language string
}

var (
	doi       = regexp.MustCompile(`^10\.[0-9]{4,9}/\S+$`)
	pkg       = regexp.MustCompile(`^[A-Za-z0-9@+_][A-Za-z0-9@+_.-]*$`)
	oa        = regexp.MustCompile(`^https://openalex.org/W[0-9]+$`)
	book      = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
	errFormat = errors.New("unrecognized or incomplete metadata feed")
)

func clean(s string, n int) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\x00", " ")), " ")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

func official(raw, host, path string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != host || !strings.HasPrefix(u.Path, path) || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return u.String()
}

func publication(id, title, org, language string) Document {
	key := strings.ToLower(strings.TrimPrefix(id, "https://doi.org/"))
	if !doi.MatchString(key) || strings.Contains(key, "\x00") {
		return Document{}
	}
	u := url.URL{Scheme: "https", Host: "doi.org", Path: "/" + key}
	return Document{key, title, org, u.String(), language}
}

// Parse never follows feed links or fetches works. Use a row decoder for
// large snapshots to avoid retaining the decoded upstream JSON tree.
func (f Feed) Parse(ctx context.Context, body []byte) ([]Document, error) {
	var docs []Document
	seen := map[string]bool{}
	add := func(d Document) {
		d.Title = clean(d.Title, 240)
		d.Byline = clean(d.Byline, 160)
		d.Language = strings.ToLower(clean(d.Language, 24))
		if d.Title == "" || d.Key == "" || len(d.Key) > 480 || d.Page == "" || len(d.Page) > 720 || seen[d.Key] || !utf8.ValidString(d.Key+d.Title+d.Byline+d.Page+d.Language) {
			return
		}
		seen[d.Key] = true
		docs = append(docs, d)
	}
	switch f.ID {
	case "knaben":
		observations, e := ParseObservations(f.ID, body)
		if e != nil {
			return nil, e
		}
		for _, m := range observations {
			add(Document{m.Hash, m.Title, m.Origin, "https://knaben.org/", ""})
		}
	case "gutenberg":
		r := csv.NewReader(bytes.NewReader(body))
		header, err := r.Read()
		if err != nil {
			return nil, errFormat
		}
		idx := map[string]int{}
		for i, k := range header {
			idx[strings.TrimPrefix(k, "\ufeff")] = i
		}
		for _, k := range []string{"Text#", "Title", "Authors", "Language"} {
			if _, ok := idx[k]; !ok {
				return nil, errFormat
			}
		}
		for {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, errFormat
			}
			id := row[idx["Text#"]]
			if book.MatchString(id) {
				add(Document{id, row[idx["Title"]], row[idx["Authors"]], "https://www.gutenberg.org/ebooks/" + id, row[idx["Language"]]})
			}
		}
	case "formula", "cask", "tvmaze":
		d := json.NewDecoder(bytes.NewReader(body))
		if t, err := d.Token(); err != nil || t != json.Delim('[') {
			return nil, errFormat
		}
		for d.More() {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if f.ID == "tvmaze" {
				var x struct {
					ID                             int
					Name, URL, Language, Premiered string
					Genres                         []string
				}
				if d.Decode(&x) != nil {
					return nil, errFormat
				}
				if x.ID > 0 {
					add(Document{strconv.Itoa(x.ID), x.Name, x.Premiered + " " + strings.Join(x.Genres, " · "), official(x.URL, "www.tvmaze.com", "/shows/"), x.Language})
				}
				continue
			}
			var x struct {
				Name        json.RawMessage
				Token, Desc string
			}
			if d.Decode(&x) != nil {
				return nil, errFormat
			}
			key, title := "", ""
			if f.ID == "formula" {
				if json.Unmarshal(x.Name, &key) != nil {
					continue
				}
				title = key
			} else {
				var names []string
				if json.Unmarshal(x.Name, &names) != nil || len(names) == 0 {
					continue
				}
				key, title = x.Token, names[0]
				if !strings.EqualFold(key, title) {
					title += " (" + key + ")"
				}
			}
			if pkg.MatchString(key) {
				add(Document{key, title, x.Desc, "https://formulae.brew.sh/" + f.ID + "/" + key, "en"})
			}
		}
		if t, e := d.Token(); e != nil || t != json.Delim(']') || d.Decode(new(any)) != io.EOF {
			return nil, errFormat
		}
	case "datacite":
		var feed struct {
			Data []struct {
				ID         string
				Attributes struct {
					Titles              []struct{ Title string }
					Publisher, Language string
				}
			}
		}
		if json.Unmarshal(body, &feed) != nil || feed.Data == nil {
			return nil, errFormat
		}
		for _, x := range feed.Data {
			a := x.Attributes
			if len(a.Titles) > 0 {
				add(publication(x.ID, a.Titles[0].Title, a.Publisher, a.Language))
			}
		}
	case "crossref":
		var feed struct {
			Message struct {
				Items []struct {
					DOI, Publisher string
					Title          []string
				}
			}
		}
		if json.Unmarshal(body, &feed) != nil || feed.Message.Items == nil {
			return nil, errFormat
		}
		for _, x := range feed.Message.Items {
			if len(x.Title) > 0 {
				add(publication(x.DOI, x.Title[0], x.Publisher, ""))
			}
		}
	case "openalex":
		var feed struct {
			Results []struct {
				ID, DOI, Language string
				Title             string `json:"display_name"`
			}
		}
		if json.Unmarshal(body, &feed) != nil || feed.Results == nil {
			return nil, errFormat
		}
		for _, x := range feed.Results {
			rec := publication(x.DOI, x.Title, "", x.Language)
			if rec.Key == "" && oa.MatchString(x.ID) {
				rec = Document{x.ID, x.Title, "", x.ID, x.Language}
			}
			add(rec)
		}
	case "kiwix":
		var feed struct {
			XMLName xml.Name `xml:"feed"`
			Entries []struct {
				Title    string `xml:"title"`
				Language string `xml:"language"`
				Links    []struct {
					Href string `xml:"href,attr"`
				} `xml:"link"`
			} `xml:"entry"`
		}
		if xml.Unmarshal(body, &feed) != nil {
			return nil, errFormat
		}
		for _, x := range feed.Entries {
			for _, l := range x.Links {
				if page := official(l.Href, "browse.library.kiwix.org", "/content/"); page != "" {
					add(Document{page, x.Title, "Kiwix", page, x.Language})
				}
			}
		}
	case "academic", "pypi", "softportal":
		var feed struct {
			XMLName xml.Name `xml:"rss"`
			Items   []struct {
				Title    string `xml:"title"`
				Link     string `xml:"link"`
				Hash     string `xml:"infohash"`
				Category string `xml:"category"`
			} `xml:"channel>item"`
		}
		if xml.Unmarshal(body, &feed) != nil || len(feed.Items) == 0 {
			return nil, errFormat
		}
		for _, x := range feed.Items {
			if f.ID == "academic" {
				h, ok := linkid.NormalizeBTIH(x.Hash)
				if ok && h != strings.Repeat("0", 40) && x.Link == "https://academictorrents.com/details/"+h {
					add(Document{h, x.Title, x.Category, x.Link, ""})
				}
				continue
			}
			page := official(x.Link, "pypi.org", "/project/")
			lang := "en"
			if f.ID == "softportal" {
				page = official(x.Link, "www.softportal.com", "/")
				lang = "ru"
			}
			add(Document{page, x.Title, x.Category, page, lang})
		}
	default:
		if err := f.parsePublisher(body, add); err != nil {
			return nil, err
		}
	}
	if f.Full && len(docs) == 0 {
		return nil, errFormat
	}
	return docs, nil
}
