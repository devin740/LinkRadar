package netsearch

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

var projectID = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)

type modProject struct {
	ID      string `json:"project_id"`
	Version string `json:"latest_version"`
	Kind    string `json:"project_type"`
	Title   string
}
type modVersion struct {
	ID      string
	Project string `json:"project_id"`
	Kind    string `json:"version_type"`
	Files   []struct {
		Primary bool
		URL     string
	}
}

// Resolve several matching projects with a single batched second request.
// Accept only the primary release file for the exact project and version.
func mods(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	var search struct{ Hits []modProject }
	const root = "https://api.modrinth.com/v2/"
	if err := c.json(ctx, root+"search?limit=10&query="+url.QueryEscape(kw), &search); err != nil {
		return nil, err
	}
	if search.Hits == nil {
		return nil, errors.New("structure_changed")
	}
	var ids []string
	byID := map[string]modProject{}
	for _, p := range search.Hits {
		if !projectID.MatchString(p.Version) || !projectID.MatchString(p.ID) || p.Title == "" {
			continue
		}
		switch p.Kind {
		case "mod", "shader", "resourcepack", "datapack":
		default:
			continue
		}
		byID[p.Version] = p
		ids = append(ids, "\""+p.Version+"\"")
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var versions []modVersion
	if err := c.json(ctx, root+"versions?ids="+url.QueryEscape("["+strings.Join(ids, ",")+"]"), &versions); err != nil {
		return nil, err
	}
	return modHits(byID, versions), nil
}
func modHits(byID map[string]modProject, versions []modVersion) []Hit {
	var hits []Hit
	for _, v := range versions {
		p, ok := byID[v.ID]
		if !ok || p.ID != v.Project || v.Kind != "release" {
			continue
		}
		prefix := "https://cdn.modrinth.com/data/" + p.ID + "/versions/" + v.ID + "/"
		for _, f := range v.Files {
			if !f.Primary || !strings.HasPrefix(f.URL, prefix) {
				continue
			}
			file, err := url.PathUnescape(strings.TrimPrefix(f.URL, prefix))
			if err != nil || strings.ContainsAny(file, "/\\?#") || !(strings.HasSuffix(file, ".jar") || strings.HasSuffix(file, ".zip")) {
				continue
			}
			if _, ok := linkid.ParseDirect(f.URL); !ok {
				continue
			}
			hits = append(hits, Hit{Key: v.ID, Title: p.Title + " · Minecraft " + p.Kind + " · " + file, Category: "游戏", PageURL: "https://modrinth.com/" + p.Kind + "/" + p.ID + "/version/" + v.ID, Links: []ingest.CandidateLink{{URI: f.URL, Evidence: "publisher"}}})
			break
		}
	}
	return hits
}
