package metadata

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/linkid"
	"golang.org/x/text/language"
)

const kiwixPageSize = 450
const audioPageSize = 500

type PageLane int

const (
	GlobalPage PageLane = iota
	PreferredPage
	EnglishPage
)

func (f Feed) HasDistributions() bool { return f.ID == "kiwix" || f.ID == "librivox" }

var audioLanguages = map[string]string{"en": "English", "ja": "Japanese", "de": "German", "fr": "French", "zh": "Chinese", "es": "Spanish", "it": "Italian", "ko": "Korean", "pt": "Portuguese", "ru": "Russian", "th": "Thai"}

// Advance one cursor per scheduled request. A language change must not
// lose the worldwide position or schedule a second request in the same run.
func (f Feed) DistributionRequest(c Cursor, preferred string, limit int) (string, Cursor, PageLane, error) {
	if !f.HasDistributions() || c.Offset < 0 || c.Offset > 10000000 || c.EnglishOffset < 0 || c.EnglishOffset > 10000000 || c.PreferredOffset < 0 || c.PreferredOffset > 10000000 || c.PreferredTurns < 0 || c.PreferredTurns > 3 {
		return "", c, GlobalPage, errFormat
	}
	u, err := url.Parse(f.Endpoint)
	if err != nil {
		return "", c, GlobalPage, err
	}
	size := kiwixPageSize
	if f.ID == "librivox" {
		size = audioPageSize
	}
	if limit < 1 || limit > size {
		limit = size
	}
	b, err := language.ParseBase(preferred)
	if err != nil || len(b.String()) != 2 {
		preferred = ""
	}
	if c.Preferred != preferred {
		c.Preferred, c.PreferredOffset, c.PreferredTurns = preferred, 0, 0
	}
	c.ETag, c.Modified = "", ""
	lane, offset, lang := GlobalPage, &c.Offset, ""
	switch {
	case f.ID == "librivox":
		// The public endpoint can return the same multilingual page for
		// different language arguments. Use only its global offset.
		c.PreferredTurns = 0
	case preferred != "" && c.PreferredTurns < 2:
		lane, offset, lang = PreferredPage, &c.PreferredOffset, preferred
		c.PreferredTurns++
	case preferred != "en" && c.PreferredTurns < 3:
		lane, offset, lang = EnglishPage, &c.EnglishOffset, "en"
		c.PreferredTurns = 3
	default:
		c.PreferredTurns = 0
	}
	q := u.Query()
	if f.ID == "librivox" {
		q.Set("fields", "id,title,language,url_zip_file,url_librivox")
		q.Set("limit", strconv.Itoa(limit))
		q.Set("offset", strconv.Itoa(*offset))
	} else {
		q.Set("count", strconv.Itoa(limit))
		q.Set("start", strconv.Itoa(*offset))
		if lang != "" {
			base, _ := language.ParseBase(lang)
			q.Set("lang", base.ISO3())
		}
	}
	*offset += limit
	u.RawQuery = q.Encode()
	return u.String(), c, lane, nil
}

func (c *Cursor) Rewind(lane PageLane) {
	switch lane {
	case PreferredPage:
		c.PreferredOffset, c.PreferredTurns = 0, 2
	case EnglishPage:
		c.EnglishOffset = 0
	default:
		c.Offset = 0
	}
}

type Distribution struct {
	Document
	Download, Category, Evidence, Label, Suffix, Aspect, LanguageSource string
	Codes                                                               []string
}

func (f Feed) Distributions(body []byte) ([]Distribution, error) {
	switch f.ID {
	case "kiwix":
		records, err := ParseKiwix(body)
		if err != nil {
			return nil, err
		}
		out := make([]Distribution, 0, len(records))
		for _, r := range records {
			aspect, codes := "resource", r.Codes
			if r.Language == "mul" {
				aspect, codes = "catalog", []string{"mul"}
			}
			out = append(out, Distribution{Document: r.Document, Download: r.Metalink, Category: "数据集", Evidence: "opds_open_access", Label: "Metalink", Suffix: " [Kiwix Metalink]", Aspect: aspect, LanguageSource: "opds_language", Codes: codes})
		}
		return out, nil
	case "librivox":
		return audioDistributions(body)
	default:
		return nil, errFormat
	}
}

var audioArchive = regexp.MustCompile(`^/compress/([A-Za-z0-9_-][A-Za-z0-9_.-]{0,180})/formats=[A-Za-z0-9 ]{1,32}&file=/([A-Za-z0-9_.-]+)\.zip$`)

func audioDistributions(body []byte) ([]Distribution, error) {
	var feed struct {
		Error string
		Books []struct {
			Title, Language string
			Page            string `json:"url_librivox"`
			Zip             string `json:"url_zip_file"`
		}
	}
	if json.Unmarshal(body, &feed) != nil || len(feed.Books) > audioPageSize {
		return nil, errFormat
	}
	if feed.Error == "Audiobooks could not be found" && feed.Books == nil {
		return nil, nil
	}
	if feed.Books == nil || feed.Error != "" {
		return nil, errFormat
	}
	seen := map[string]bool{}
	var out []Distribution
	for _, book := range feed.Books {
		page := official(book.Page, "librivox.org", "/")
		title := clean(book.Title, 240)
		if title == "" || page == "" || page == "https://librivox.org/" || len(page) > 480 || seen[page] {
			continue
		}
		seen[page] = true
		d := Distribution{Document: Document{page, title, clean(book.Language, 64), page, ""}, Category: "有声书", Label: "ZIP", Evidence: "librivox_zip", Aspect: "audio", LanguageSource: "librivox_language"}
		for code, name := range audioLanguages {
			if strings.EqualFold(book.Language, name) {
				d.Language = code
				d.Codes = []string{code}
				break
			}
		}
		// Accept only a publisher-supplied archive whose item and ZIP agree.
		// A book with no download remains searchable as a reference.
		if raw := official(book.Zip, "archive.org", "/compress/"); raw != "" {
			u, _ := url.Parse(raw)
			if m := audioArchive.FindStringSubmatch(u.Path); len(m) == 3 && m[1] == m[2] && u.EscapedPath() == (&url.URL{Path: u.Path}).EscapedPath() {
				if _, err := linkid.Parse(raw); err == nil {
					d.Download = raw
				}
			}
		}
		out = append(out, d)
	}
	if len(feed.Books) > 0 && len(out) == 0 {
		return nil, errFormat
	}
	return out, nil
}
