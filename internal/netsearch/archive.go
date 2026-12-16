package netsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Discover openly licensed material directly from the archive. A catalog
// match alone is not evidence of a file. Only use this round's manifest.
type archiveSearch struct{ base string }

func (a archiveSearch) ID() string   { return "archive" }
func (a archiveSearch) Name() string { return "Internet Archive" }
func (a archiveSearch) Home() string { return a.base }

var archiveID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
var ccLicense = regexp.MustCompile(`^https?://(www\.)?creativecommons\.org/(licenses/by(-nc)?(-sa|-nd)?|publicdomain/(zero|mark))/[0-9]+\.[0-9]+(/[a-zA-Z-]+)?/?$`)

type archiveItem struct {
	Metadata struct {
		Identifier, Title, LicenseURL, MediaType string
		Restricted                               json.RawMessage `json:"access-restricted-item"`
	}
	Files []struct {
		Name, Source string
		Private      json.RawMessage
	}
}

func (item archiveItem) hit(id string) (Hit, bool) {
	m := item.Metadata
	if !archiveID.MatchString(id) || m.Identifier != id || strings.TrimSpace(m.Title) == "" || !ccLicense.MatchString(m.LicenseURL) || len(m.Restricted) > 0 {
		return Hit{}, false
	}
	h := Hit{Key: id, Title: squash(m.Title), PageURL: "https://archive.org/details/" + id}
	switch m.MediaType {
	case "texts":
		h.Category = "电子书"
	case "audio":
		h.Category = "音频"
	case "movies":
		h.Category = "视频"
	case "software":
		h.Category = "软件"
	default:
		return Hit{}, false
	}
	// Avoid thumbnails, generated metadata, private files and untrusted paths.
	for _, f := range item.Files {
		if f.Source != "original" || len(f.Private) > 0 || len(f.Name) > 512 || strings.ContainsAny(f.Name, "\\\r\n") {
			continue
		}
		parts := strings.Split(f.Name, "/")
		safe := true
		for i, part := range parts {
			if part == "" || part == "." || part == ".." {
				safe = false
				break
			}
			parts[i] = url.PathEscape(part)
		}
		if !safe {
			continue
		}
		if link, ok := Link("https://archive.org/download/"+id+"/"+strings.Join(parts, "/"), ""); ok {
			h.Links = append(h.Links, link)
			if len(h.Links) == 4 {
				break
			}
		}
	}
	return h, len(h.Links) > 0
}

func (a archiveSearch) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	client := *c
	client.Interval = max(c.Interval, time.Second)
	get := func(path string, dst any) error {
		r, err := client.Do(ctx, "GET", a.base+path, nil, map[string]string{"Accept": "application/json"})
		if err != nil {
			return err
		}
		if json.Unmarshal(r.Body, dst) != nil {
			return errors.New("structure_changed")
		}
		return nil
	}
	// Escape the only two special characters inside a quoted search phrase.
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(kw)
	params := url.Values{"q": {`title:"` + escaped + `" AND licenseurl:* AND (mediatype:movies OR mediatype:audio OR mediatype:software OR mediatype:texts)`}, "fl[]": {"identifier"}, "rows": {"2"}, "output": {"json"}}
	var results struct {
		Response *struct{ Docs []struct{ Identifier string } }
	}
	if err := get("/advancedsearch.php?"+params.Encode(), &results); err != nil {
		return nil, err
	}
	if results.Response == nil || results.Response.Docs == nil {
		return nil, errors.New("structure_changed")
	}
	var hits []Hit
	for _, doc := range results.Response.Docs[:min(2, len(results.Response.Docs))] {
		id := doc.Identifier
		if !archiveID.MatchString(id) {
			continue
		}
		var item archiveItem
		if err := get("/metadata/"+id, &item); err != nil {
			return hits, err
		}
		if h, ok := item.hit(id); ok {
			hits = append(hits, h)
		}
	}
	return hits, nil
}
