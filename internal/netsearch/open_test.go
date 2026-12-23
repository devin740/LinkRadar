package netsearch

import (
	"encoding/json"
	"testing"
)

func TestOpenCatalogs(t *testing.T) {
	cases := map[catalog]string{
		"commons":   `{"query":{"pages":{"1":{"title":"File:東京.webm","imageinfo":[{"url":"https://upload.wikimedia.org/a/東京.webm","descriptionurl":"https://commons.wikimedia.org/wiki/File:Tokyo.webm"}]}}}}`,
		"zenodo":    `{"hits":{"hits":[{"id":111,"metadata":{"title":"climate","access_right":"open"},"files":[{"key":"climate data.zip","size":123},{"key":"../secret.zip","size":123}]},{"id":999,"metadata":{"title":"private","access_right":"restricted"},"files":[{"key":"x.zip","size":100}]}]}}`,
		"gutendex":  `{"results":[{"id":84,"title":"Frankenstein","languages":["en"],"formats":{"application/epub+zip":"https://www.gutenberg.org/ebooks/84.epub3.images","application/octet-stream":"https://www.gutenberg.org/cache/epub/84/pg84-h.zip"}}]}`,
		"openverse": `{"results":[{"title":"rain","license":"cc0","url":"https://cdn.example.org/rain.wav","foreign_landing_url":"https://example.org/rain"},{"title":"rain","license":"cc0","url":"https://cdn.example.org/previews/rain.wav","foreign_landing_url":"https://example.org/rain"}]}`,
	}
	for id, raw := range cases {
		var data catalogReply
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			t.Fatal(err)
		}
		hits, err := id.openHits(data)
		if err != nil || len(hits) != 1 {
			t.Errorf("%s: %v %v", id, hits, err)
		} else if id == "gutendex" && (len(hits[0].Links) != 2 || len(hits[0].Meta.Languages) != 1) {
			t.Fatal("missing formats or book language")
		}
	}
	p := NewPlan("Pride and Prejudice", "zh", "", "", "")
	if p.Language != "en" {
		t.Fatal(p.Language)
	}
	for _, engine := range p.BackgroundPool(configuredFixtures()) {
		if OpenCatalog(engine.ID()) {
			t.Fatal("interactive engine used in background")
		}
	}
	p.Sources = []string{"gutendex", "commons", "modrinth"}
	p.Category = "book"
	first, _ := p.Route(configuredFixtures())
	if len(first) != 1 || first[0].ID() != "gutendex" {
		t.Fatal(first)
	}
	p.Platform = "magnet"
	if first, _ := p.Route(configuredFixtures()); len(first) != 0 {
		t.Fatal(first)
	}
}
func TestModrinthPrimaryOnly(t *testing.T) {
	var versions []modVersion
	if err := json.Unmarshal([]byte(`[{"id":"v1","project_id":"p1","version_type":"release","files":[{"primary":true,"url":"https://cdn.modrinth.com/data/p1/versions/v1/demo.jar"},{"primary":true,"url":"https://cdn.modrinth.com/data/p2/versions/v1/demo.jar"}]}]`), &versions); err != nil {
		t.Fatal(err)
	}
	projects := map[string]modProject{"v1": {ID: "p1", Kind: "mod", Title: "Example"}}
	if len(modHits(projects, versions)) != 1 {
		t.Fatal("wrong number of links")
	}
	versions[0].Project = "other"
	if len(modHits(projects, versions)) != 0 {
		t.Fatal("cross-project file")
	}
}
