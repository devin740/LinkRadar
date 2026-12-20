// Package metadata reads fixed publisher feeds. Directory URLs never become
// request targets unless separately reviewed in the endpoint or seed list.
package metadata

import (
	_ "embed"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

//go:embed inventory.tsv
var inventory string

// Inventory returns the embedded five-column source directory. It contains
// identifiers and discovery modes, not authorizations to crawl sites.
func Inventory() string { return inventory }

var repositories = map[string][]string{}

// WebSeeds are landing pages for the ordinary crawler (including robots,
// per-site quotas, administrator exclusions and existing frontier dedup).
var WebSeeds []string

func init() {
	Feeds = append(Feeds, Publishers...)
	pages := map[string]string{
		"sourceforge": "/directory/", "flathub": "/apps/collection/popular",
		"foss": "/packages/", "debian": "/", "cran": "/web/packages/",
		"tf": "/datasets", "gitlab": "/explore/projects", "hackage": "/packages/",
		"pub": "/packages", "itch": "/games/free", "datav": "/", "doab": "/",
		"fig": "/", "zen": "/communities/", "worldbank": "/", "dataeu": "/en",
		"commons": "/wiki/Main_Page", "arxiv": "/list/cs/recent",
		"loc": "/collections/", "linuxtracker": "/", "fossbt": "/",
		"europe": "/en/collections", "pmc": "/", "openair": "/",
	}
	for _, line := range strings.Split(strings.TrimSpace(inventory), "\n") {
		v := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(v) != 5 {
			panic("invalid metadata inventory")
		}
		if v[3] != "-" || v[4] != "-" {
			for i, key := range []string{"datacite", "openalex"} {
				if v[3+i] != "-" {
					repositories[key] = append(repositories[key], strings.Split(v[3+i], ",")...)
				}
			}
		}
		if path, ok := pages[v[0]]; ok && (v[1] == "B" || v[1] == "I" || v[1] == "F") {
			WebSeeds = append(WebSeeds, "https://"+v[2]+path)
		}
	}
}

type Feed struct {
	ID, Name, Endpoint string
	Interval           int
	Full               bool
}

// An endpoint is independent from the site crawler. Poll only one page
// per scheduled run, never use a next URL returned by an upstream.
var Feeds = []Feed{
	{"academic", "Academic Torrents", "https://academictorrents.com/database.xml", 86400, true},
	{"gutenberg", "Project Gutenberg", "https://www.gutenberg.org/cache/epub/feeds/pg_catalog.csv", 86400, true},
	{"formula", "Homebrew Formulae", "https://formulae.brew.sh/api/formula.json", 86400, true},
	{"cask", "Homebrew Casks", "https://formulae.brew.sh/api/cask.json", 86400, true},
	{"pypi", "PyPI", "https://pypi.org/rss/updates.xml", 1800, false},
	{"softportal", "SoftPortal", "https://www.softportal.com/rss/rss-soft-update.xml", 7200, false},
	{"kiwix", "Kiwix", "https://opds.library.kiwix.org/catalog/v2/entries", 1800, false},
	{"tvmaze", "TVmaze", "https://api.tvmaze.com/shows", 1800, false},
	{"crossref", "Crossref", "https://api.crossref.org/works", 900, false},
	{"datacite", "DataCite", "https://api.datacite.org/dois", 600, false},
	{"openalex", "OpenAlex", "https://api.openalex.org/works", 7200, false},
}

func Find(source string) (Feed, error) {
	for _, f := range Feeds {
		if source == "meta-"+f.ID {
			return f, nil
		}
	}
	return Feed{}, errors.New("unknown metadata source")
}

type Cursor struct {
	Preferred       string `json:"preferred,omitempty"`
	EnglishOffset   int    `json:"english_offset,omitempty"`
	PreferredOffset int    `json:"preferred_offset,omitempty"`
	PreferredTurns  int    `json:"preferred_turns,omitempty"`
	Offset          int    `json:"offset,omitempty"`
	Page            int    `json:"page,omitempty"`
	ETag            string `json:"etag,omitempty"`
	Modified        string `json:"modified,omitempty"`
}

var repoID = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func (f Feed) Request(c Cursor) (string, Cursor, error) {
	next := Cursor{}
	if c.Offset < 0 || c.Offset > 10000000 || c.Page < 0 || c.Page > 1000000 {
		return "", next, errors.New("invalid metadata cursor")
	}
	q := url.Values{}
	switch f.ID {
	case "datacite", "openalex":
		ids := repositories[f.ID]
		if c.Offset >= len(ids) {
			c.Offset = 0
		}
		// Cover every repository before going deeper into the same group.
		end := min(len(ids), c.Offset+10)
		group := ids[c.Offset:end]
		for _, id := range group {
			if !repoID.MatchString(id) {
				return "", next, errors.New("invalid repository")
			}
		}
		next.Offset, next.Page = end, c.Page
		if end == len(ids) {
			next.Offset = 0
			next.Page = (c.Page + 1) % 50
		}
		if f.ID == "datacite" {
			q.Set("client-id", strings.Join(group, ","))
			q.Set("page[size]", "200")
			q.Set("page[number]", strconv.Itoa(c.Page+1))
			q.Set("fields[dois]", "titles,doi,publisher,language")
		} else {
			q.Set("filter", "locations.source.id:"+strings.Join(group, "|"))
			q.Set("select", "id,display_name,doi,language")
			q.Set("per_page", "100")
			q.Set("page", strconv.Itoa(c.Page+1))
		}
	case "crossref":
		// Crossref cursors expire between runs. Use bounded recent publication
		// slices with overlap and upserts for a moving index.
		q.Set("select", "DOI,title,publisher")
		q.Set("sort", "indexed")
		q.Set("order", "desc")
		q.Set("rows", "250")
		q.Set("offset", strconv.Itoa(c.Offset))
		next.Offset = (c.Offset + 250) % 10000
	case "kiwix":
		q.Set("start", strconv.Itoa(c.Offset))
		q.Set("count", "100")
		next.Offset = c.Offset + 100
	case "knaben":
		q.Set("s", "50")
		q.Set("o", "date")
		q.Set("d", "desc")
		q.Set("f", strconv.Itoa(50*(c.Page%10)))
		next.Page = (c.Page + 1) % 10
	case "openlib":
		subjects := []string{"open_source_software", "science", "architecture", "mathematics", "computer_science", "history", "geography", "art", "literature", "programming", "education", "physics"}
		next.Offset = (c.Offset + 1) % len(subjects)
		next.Page = c.Page
		if next.Offset == 0 {
			next.Page = (c.Page + 1) % 20
		}
		return "https://openlibrary.org/subjects/" + subjects[c.Offset%len(subjects)] + ".json?limit=50&offset=" + strconv.Itoa(50*(c.Page%20)), next, nil
	case "fig", "gitlab", "crates", "zen", "pub", "winget":
		u, e := url.Parse(f.Endpoint)
		if e != nil {
			return "", next, e
		}
		args := u.Query()
		args.Set("page", strconv.Itoa(1+c.Page%10))
		u.RawQuery = args.Encode()
		next.Page = (c.Page + 1) % 10
		return u.String(), next, nil
	case "tvmaze":
		q.Set("page", strconv.Itoa(c.Page))
		next.Page = c.Page + 1
	default:
		return f.Endpoint, next, nil
	}
	return f.Endpoint + "?" + q.Encode(), next, nil
}
