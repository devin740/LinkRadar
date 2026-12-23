package metadata

import (
	"strings"
	"testing"
)

func TestExtensionFormats(t *testing.T) {
	hash := strings.Repeat("a", 40)
	payloads := map[string]string{
		"fossbt":    `<rss><channel><item><title>Atlas</title><link>https://releasefeed.example/games/test/</link></item></channel></rss>`,
		"fdroid":    `<feed><entry><title>Atlas</title><link rel="alternate" href="https://f-droid.org/en/news/test/"/></entry></feed>`,
		"arxiv":     `<rss><channel><item><title>Atlas</title><link>https://arxiv.org/abs/2301.1111</link></item></channel></rss>`,
		"openlib":   `{"works":[{"key":"/works/OL555W","title":"Atlas"}]}`,
		"gitlab":    `[{"id":1,"visibility":"public","web_url":"https://gitlab.com/u/r","path_with_namespace":"Atlas"}]`,
		"codeberg":  `{"data":[{"id":2,"html_url":"https://codeberg.org/u/r","full_name":"Atlas"}]}`,
		"npm":       `{"name":"Atlas","version":"1.0"}`,
		"crates":    `{"crates":[{"name":"Atlas","max_version":"2"}]}`,
		"ruby":      `[{"name":"Atlas","version":"2"}]`,
		"pub":       `{"packages":[{"name":"Atlas","latest":{"version":"2"}}]}`,
		"commons":   `{"query":{"allimages":[{"title":"Atlas","descriptionurl":"https://commons.wikimedia.org/wiki/File:Atlas.jpg"}]}}`,
		"zen":       `{"hits":{"hits":[{"metadata":{"title":"Atlas","access_right":"open"},"links":{"html":"https://zenodo.org/records/123"}}]}}`,
		"mods":      `{"hits":[{"title":"Atlas","project_id":"abcd","license":"MIT"}]}`,
		"librivox":  `{"books":[{"title":"Atlas","url_librivox":"https://librivox.org/atlas/"}]}`,
		"winget":    `[{"sha":"` + hash + `","html_url":"https://github.com/microsoft/winget-pkgs/commit/` + hash + `","commit":{"message":"Atlas"}}]`,
		"hashquery": `{"hits":[{"hash":"` + hash + `","title":"Atlas","bytes":999}]}`,
		"fig":       `[{"title":"Atlas","url_public_html":"https://figshare.com/articles/dataset/Atlas/123"}]`,
	}
	for _, f := range Publishers {
		t.Run(f.ID, func(t *testing.T) {
			if f.Endpoint == "" {
				f.Endpoint = "https://" + f.ID + ".example/"
				if f.ID == "fossbt" {
					f.Endpoint = "https://releasefeed.example/"
				}
			}
			body := payloads[f.ID]
			items, err := f.Parse(t.Context(), []byte(body))
			if err != nil || len(items) != 1 || !strings.Contains(items[0].Title, "Atlas") {
				t.Fatal(items, err)
			}
			for _, bad := range []string{"", body[:len(body)-1], "<html>sign in</html>"} {
				if items, err = f.Parse(t.Context(), []byte(bad)); err == nil || len(items) > 0 {
					t.Fatal("accepted invalid feed")
				}
			}
		})
	}
	b := `{"success":true,"results":[{"title":"Linux","infohash":"` + hash + `","size":25},{"title":"duplicate","infohash":"` + hash + `"}]}`
	obs, e := ParseObservations("hashindex", []byte(b))
	if e != nil || len(obs) != 1 || obs[0].Size != 25 {
		t.Fatal(obs, e)
	}
	if _, e = ParseObservations("hashindex", []byte(`{"success":false}`)); e == nil {
		t.Fatal("ignored rejection")
	}
}
