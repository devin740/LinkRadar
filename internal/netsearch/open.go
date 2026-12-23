package netsearch

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// OpenCatalog identifies interactive public APIs. They are subject
// to the same source snapshot, external-search consent and quota as other engines.
func OpenCatalog(id string) bool {
	switch id {
	case "kiwix", "arxiv", "librivox", "gutendex", "zenodo", "commons", "openverse", "modrinth":
		return true
	}
	return false
}

type catalogReply struct {
	Results []struct {
		ID                  any
		Title, URL, License string
		Landing             string `json:"foreign_landing_url"`
		Languages           []string
		Formats             map[string]string
		Authors             []struct{ Name string }
		Mature              bool
	}
	Hits struct {
		Hits []struct {
			ID       int64
			Metadata struct {
				Title  string
				Access string `json:"access_right"`
			}
			Files []struct {
				Key  string
				Size int64
			}
		}
	}
	Query struct {
		Pages map[string]struct {
			Title     string
			ImageInfo []struct{ URL, DescriptionURL string }
		}
	}
	Error         *struct{ Code string }
	BatchComplete *string
}

func (a catalog) open(ctx context.Context, c *Client, kw, home string) ([]Hit, error) {
	q := url.QueryEscape(kw)
	var endpoint string
	switch a {
	case "gutendex":
		endpoint = "/books/?search=" + q
	case "zenodo":
		endpoint = "/api/records?type=dataset&access_right=open&size=12&q=" + q
	case "commons":
		endpoint = "/w/api.php?action=query&generator=search&gsrnamespace=6&gsrlimit=16&prop=imageinfo&iiprop=url&format=json&gsrsearch=" + url.QueryEscape(kw+" filetype:audio|video")
	case "openverse":
		endpoint = "/v1/audio/?license=cc0&excluded_source=freesound&q=" + q
	}
	var data catalogReply
	short, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := c.json(short, home+endpoint, &data); err != nil {
		return nil, err
	}
	return a.openHits(data)
}
func (a catalog) openHits(data catalogReply) ([]Hit, error) {
	var hits []Hit
	if data.Error != nil && strings.Contains(data.Error.Code, "busy") {
		return nil, errors.New("rate_limited")
	}
	if data.Error != nil || data.Results == nil && data.Hits.Hits == nil && data.BatchComplete == nil && data.Query.Pages == nil {
		return nil, errors.New("structure_changed")
	}
	add := func(title, page, category, raw, host string) {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host != host || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(title) == "" || len(hits) >= 16 {
			return
		}
		l, ok := linkid.ParseDirect(raw)
		if !ok {
			return
		}
		hits = append(hits, Hit{Key: hashKey(l.Identity), Title: title, Category: category, PageURL: page, Links: []ingest.CandidateLink{{URI: raw, Evidence: "publisher"}}})
	}
	switch a {
	case "gutendex":
		for _, r := range data.Results {
			id, ok := r.ID.(float64)
			if !ok || id < 1 || id != float64(int64(id)) {
				continue
			}
			title := r.Title
			if len(r.Authors) > 0 {
				title += " — " + r.Authors[0].Name
			}
			page := "https://www.gutenberg.org/ebooks/" + strconv.FormatInt(int64(id), 10)
			before := len(hits)
			for _, mime := range []string{"application/epub+zip", "application/octet-stream"} {
				add(title, page, "书籍", r.Formats[mime], "www.gutenberg.org")
			}
			if len(hits) > before {
				// Keep different formats of one edition on the same card.
				first := &hits[before]
				first.Key = hashKey(page)
				for _, h := range hits[before+1:] {
					first.Links = append(first.Links, h.Links...)
				}
				hits = hits[:before+1]
				for _, lang := range r.Languages {
					if len(lang) == 2 && lang[0] >= 'a' && lang[0] <= 'z' && lang[1] >= 'a' && lang[1] <= 'z' {
						first.Meta.Languages = append(first.Meta.Languages, ingest.LanguageEvidence{Aspect: "resource", Language: lang, Source: "gutendex", Confidence: 95})
					}
				}
			}
		}
	case "zenodo":
		for _, r := range data.Hits.Hits {
			if r.ID <= 0 || r.Metadata.Access != "open" {
				continue
			}
			page := "https://zenodo.org/records/" + strconv.FormatInt(r.ID, 10)
			before := len(hits)
			for _, f := range r.Files {
				if f.Size < 1 || f.Key != path.Base(f.Key) || strings.Contains(f.Key, "\\") {
					continue
				}
				add(r.Metadata.Title+" · "+f.Key, page, "数据集", page+"/files/"+url.PathEscape(f.Key), "zenodo.org")
				if len(hits)-before >= 3 {
					break
				}
			}
		}
	case "commons":
		for _, r := range data.Query.Pages {
			if len(r.ImageInfo) == 0 {
				continue
			}
			f := r.ImageInfo[0]
			if !strings.HasPrefix(f.DescriptionURL, "https://commons.wikimedia.org/wiki/") {
				continue
			}
			cat := "音乐"
			switch strings.ToLower(path.Ext(f.URL)) {
			case ".webm", ".ogv", ".mp4":
				cat = "影视"
			}
			add(strings.TrimPrefix(r.Title, "File:"), f.DescriptionURL, cat, f.URL, "upload.wikimedia.org")
		}
	case "openverse":
		for _, r := range data.Results {
			if r.Mature || r.License != "cc0" || strings.Contains(r.URL, "/previews/") {
				continue
			}
			page, err := url.Parse(r.Landing)
			if err != nil || page.Scheme != "https" || page.User != nil || page.Host == "" {
				continue
			}
			u, err := url.Parse(r.URL)
			if err != nil || u.Host == "" {
				continue
			}
			add(r.Title, r.Landing, "音效", r.URL, u.Host)
		}
	}
	return hits, nil
}
