package metadata

import (
	"encoding/json"
	"encoding/xml"
	"net/url"
	"strings"
)

// Only reviewed publisher endpoints are executable. The registry cannot set
// a URL or network policy. New subscriptions start off, including on upgrades.
var Publishers = []Feed{
	{"knaben", "Knaben · browse", "https://api.knaben.org/v2/browse", 14400, false},
	{"fossbt", "FOSS Torrents", "https://fosstorrents.com/feed/rss.xml", 7200, false},
	{"openlib", "Open Library · subjects", "https://openlibrary.org/subjects/open_source_software.json?limit=50", 86400, false},
	{"gitlab", "GitLab · public projects", "https://gitlab.com/api/v4/projects?visibility=public&simple=true&per_page=50&order_by=last_activity_at", 7200, false},
	{"codeberg", "Codeberg · public projects", "https://codeberg.org/api/v1/repos/search?limit=30&sort=updated", 14400, false},
	{"npm", "npm · CLI releases", "https://registry.npmjs.org/npm/latest", 21600, false},
	{"crates", "crates.io · Rust releases", "https://crates.io/api/v1/crates?per_page=50&sort=recent-updates", 7200, false},
	{"zen", "Zenodo · public deposits", "https://zenodo.org/api/records?size=25&sort=mostrecent&access_status=open", 14400, false},
	{"commons", "Wikimedia Commons · files", "https://commons.wikimedia.org/w/api.php?action=query&list=allimages&aisort=timestamp&aidir=older&ailimit=50&format=json", 7200, false},
	{"mods", "Modrinth · projects", "https://api.modrinth.com/v2/search?index=newest&limit=50", 7200, false},
	{"librivox", "LibriVox · audiobooks", "https://librivox.org/api/feed/audiobooks/?format=json&limit=50", 21600, false},
	{"ruby", "RubyGems · releases", "https://rubygems.org/api/v1/activity/latest.json", 7200, false},
	{"pub", "pub.dev · packages", "https://pub.dev/api/packages", 14400, false},
	{"winget", "WinGet · package changes", "https://api.github.com/repos/microsoft/winget-pkgs/commits?per_page=50", 14400, false},
	{"fdroid", "F-Droid · official feed", "https://f-droid.org/feed.xml", 43200, false},
	{"fig", "Figshare · public records", "https://api.figshare.com/v2/articles?page_size=50&order=published_date&order_direction=desc", 14400, false},
	{"arxiv", "arXiv · computer science", "https://rss.arxiv.org/rss/cs.IR", 21600, false},
}

func (f Feed) Optional() bool {
	for _, x := range Publishers {
		if f.ID == x.ID {
			return true
		}
	}
	return false
}
func (f Feed) parsePublisher(body []byte, add func(Document)) error {
	if f.ID == "fossbt" || f.ID == "fdroid" || f.ID == "arxiv" {
		var rss struct {
			XMLName xml.Name
			Items   []struct {
				Title     string `xml:"title"`
				Link      string `xml:"link"`
				Date      string `xml:"pubDate"`
				Enclosure struct {
					URL string `xml:"url,attr"`
				} `xml:"enclosure"`
			} `xml:"channel>item"`
		}
		if xml.Unmarshal(body, &rss) != nil {
			return errFormat
		}
		if rss.XMLName.Local == "feed" && f.ID == "fdroid" {
			var atom struct {
				Entries []struct {
					Title string `xml:"title"`
					Links []struct {
						Href string `xml:"href,attr"`
						Rel  string `xml:"rel,attr"`
					} `xml:"link"`
				} `xml:"entry"`
			}
			if xml.Unmarshal(body, &atom) != nil || atom.Entries == nil {
				return errFormat
			}
			for _, entry := range atom.Entries {
				for _, link := range entry.Links {
					if link.Rel != "" && link.Rel != "alternate" {
						continue
					}
					if page := official(link.Href, "f-droid.org", "/"); page != "" {
						add(Document{page, entry.Title, "F-Droid News", page, "en"})
						break
					}
				}
			}
			return nil
		}
		if rss.XMLName.Local != "rss" {
			return errFormat
		}
		host := map[string]string{"fossbt": "fosstorrents.com", "fdroid": "f-droid.org", "arxiv": "arxiv.org"}[f.ID]
		accepted := 0
		for _, x := range rss.Items {
			page := official(x.Link, host, "/")
			if page != "" {
				accepted++
				add(Document{page, x.Title, x.Date, page, "en"})
			}
		}
		if len(rss.Items) > 0 && accepted == 0 {
			return errFormat
		}
		return nil
	}
	var data any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if !json.Valid(body) || dec.Decode(&data) != nil {
		return errFormat
	}
	obj := func(v any) map[string]any { m, _ := v.(map[string]any); return m }
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return v }
	root := obj(data)
	arr := data
	switch f.ID {
	case "npm":
		arr = []any{root}
	case "openlib":
		arr = root["works"]
	case "codeberg":
		arr = root["data"]
	case "crates":
		arr = root["crates"]
	case "zen":
		arr = obj(root["hits"])["hits"]
	case "commons":
		arr = obj(root["query"])["allimages"]
	case "mods":
		arr = root["hits"]
	case "librivox":
		arr = root["books"]
	case "pub":
		arr = root["packages"]
	case "gitlab", "ruby", "winget", "fig":
	default:
		return errFormat
	}
	items, ok := arr.([]any)
	if !ok {
		return errFormat
	}
	used := 0
	for _, v := range items {
		m := obj(v)
		var title, note, page, id, lang string
		name := str(m, "name")
		switch f.ID {
		case "openlib":
			k := str(m, "key")
			if !strings.HasPrefix(k, "/works/OL") || !strings.HasSuffix(k, "W") || !pkg.MatchString(strings.TrimPrefix(k, "/works/")) {
				continue
			}
			title = str(m, "title")
			page = "https://openlibrary.org" + k
			if a, _ := m["authors"].([]any); len(a) > 0 {
				note = str(obj(a[0]), "name")
			}
		case "gitlab", "codeberg":
			page = official(str(m, "web_url"), "gitlab.com", "/")
			title = str(m, "path_with_namespace")
			if f.ID == "codeberg" {
				page = official(str(m, "html_url"), "codeberg.org", "/")
				title = str(m, "full_name")
			}
			if m["private"] == true || m["visibility"] != nil && m["visibility"] != "public" {
				continue
			}
			note = str(m, "description")
			if num, ok := m["id"].(json.Number); ok {
				id = string(num)
			}
		case "npm", "crates", "ruby", "pub":
			if !pkg.MatchString(name) || name == "." || name == ".." {
				continue
			}
			base := map[string]string{"npm": "https://www.npmjs.com/package/", "crates": "https://crates.io/crates/", "ruby": "https://rubygems.org/gems/", "pub": "https://pub.dev/packages/"}[f.ID]
			page = base + url.PathEscape(name)
			version := str(m, "version")
			note = str(m, "description")
			switch f.ID {
			case "pub":
				version = str(obj(m["latest"]), "version")
				note = str(obj(obj(m["latest"])["pubspec"]), "description")
			case "crates":
				version = str(m, "max_version")
			case "ruby":
				note = str(m, "info")
			}
			if version == "" {
				continue
			}
			title = name + " " + version
			id = name + "@" + version
		case "zen":
			meta := obj(m["metadata"])
			title = str(meta, "title")
			if str(meta, "access_right") != "open" && str(obj(m["access"]), "status") != "open" {
				continue
			}
			note = str(meta, "doi") + " " + str(obj(meta["license"]), "id")
			page = official(str(obj(m["links"]), "self_html"), "zenodo.org", "/records/")
			if page == "" {
				page = official(str(obj(m["links"]), "html"), "zenodo.org", "/records/")
			}
		case "commons":
			title = str(m, "title")
			note = str(m, "timestamp")
			page = official(str(m, "descriptionurl"), "commons.wikimedia.org", "/wiki/File:")
		case "mods":
			title = str(m, "title")
			note = str(m, "author") + " · " + str(m, "license")
			id = str(m, "project_id")
			if !pkg.MatchString(id) {
				continue
			}
			page = "https://modrinth.com/project/" + id
		case "librivox":
			title = str(m, "title")
			note = str(m, "language")
			page = official(str(m, "url_librivox"), "librivox.org", "/")
		case "fig":
			title = str(m, "title")
			note = str(m, "doi")
			page = official(str(m, "url_public_html"), "figshare.com", "/articles/")
		case "winget":
			page = official(str(m, "html_url"), "github.com", "/microsoft/winget-pkgs/commit/")
			title = strings.SplitN(str(obj(m["commit"]), "message"), "\n", 2)[0]
			note = "WinGet · manifest change"
			if len(str(m, "sha")) != 40 {
				continue
			}
		}
		if title == "" || page == "" {
			continue
		}
		if id == "" {
			id = page
		}
		used++
		add(Document{id, title, note, page, lang})
	}
	if len(items) > 0 && used == 0 {
		return errFormat
	}
	return nil
}
