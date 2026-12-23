package metadata

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestInventory(t *testing.T) {
	if len(strings.Split(strings.TrimSpace(inventory), "\n")) != 3 {
		t.Fatal("incomplete inventory")
	}
	for id, n := range map[string]int{"openalex": 25, "datacite": 33} {
		if len(repositories[id]) != 0 {
			t.Fatal("unexpected source")
		}
		defer delete(repositories, id)
		for i := 0; i < n; i++ {
			repositories[id] = append(repositories[id], fmt.Sprintf("test%04d", i))
		}
		f, _ := Find("meta-" + id)
		if f.Endpoint == "" {
			f.Endpoint = "https://" + id + ".example/"
		}
		var c Cursor
		hits := map[string]bool{}
		for c.Page == 0 {
			u, next, err := f.Request(c)
			if err != nil || !strings.HasPrefix(u, f.Endpoint+"?") || c == next {
				t.Fatal(c, next, err)
			}
			for _, key := range repositories[id][c.Offset:min(len(repositories[id]), c.Offset+10)] {
				if !strings.Contains(u, key) || hits[key] {
					t.Fatal("missing or repeated", key)
				}
				hits[key] = true
			}
			c = next
		}
		if len(hits) != n || c.Offset != 0 {
			t.Fatal(id, len(hits), c)
		}
	}
	if !slices.Equal(WebSeeds, []string{"https://www.python.org/downloads/source/", "https://curl.se/download.html", "https://www.sqlite.org/download.html"}) {
		t.Fatal("seed selection")
	}
}

func TestPublishers(t *testing.T) {
	for id, body := range map[string]string{
		"academic":    `<rss><channel><item><infohash>0123456789012345678901234567890123456789</infohash><title>Data</title><link>https://academic.example/details/0123456789012345678901234567890123456789</link></item></channel></rss>`,
		"formula":     `[{"name":"zsh","desc":"Shell"},{"name":"../untrusted"},{"name":"zsh"}]`,
		"cask":        `[{"name":["Firefox"],"token":"firefox"}]`,
		"pypi":        `<rss><channel><item><title>Pkg</title><link>https://pypi.org/project/p/</link></item><item><title>Wrong</title><link>https://pypi.org@bad.invalid/project/p/</link></item></channel></rss>`,
		"updatesfeed": `<rss><channel><item><title>Привет</title><link>https://updatesfeed.example/app</link></item></channel></rss>`,
		"kiwix":       `<feed><entry><title>Docs</title><link href="https://browse.library.kiwix.org/content/test"/></entry></feed>`,
		"gutenberg":   "Text#,Title,Authors,Language\n1,Title,Name,en\n",
		"openalex":    `{"results":[{"id":"https://openalex.org/W123","display_name":"Article"}]}`,
		"datacite":    `{"data":[{"id":"10.1234/Ab","attributes":{"titles":[{"title":"Article"}]}}]}`,
		"crossref":    `{"message":{"items":[{"DOI":"10.1234/Ab","title":["Article"]}]}}`,
		"tvmaze":      `[{"id":1,"name":"Show","url":"https://www.tvmaze.com/shows/1/show"}]`,
	} {
		f, err := Find("meta-" + id)
		if err != nil {
			t.Fatal(err)
		}
		if f.Endpoint == "" {
			f.Endpoint = "https://" + id + ".example/"
		}
		docs, err := f.Parse(t.Context(), []byte(body))
		if err != nil || len(docs) != 1 || !strings.HasPrefix(docs[0].Page, "https://") {
			t.Fatalf("%s: %+v %v", id, docs, err)
		}
		if _, err = f.Parse(t.Context(), []byte("<html>error</html>")); err == nil {
			t.Fatal(id)
		}
	}
}

func TestKiwixMultipleLanguages(t *testing.T) {
	body := []byte(`<feed><entry><title>TED string theory</title><language>eng,ara,deu,spa,fas,fra,heb</language><language>zho,eng</language><link href="https://browse.library.kiwix.org/content/ted_mul_string-theory"/></entry>
 <entry><title>Docs</title><language>fra</language><link href="https://browse.library.kiwix.org/content/docs_fr"/></entry>
 <entry><title>Talks</title><language>eng</language><link href="https://browse.library.kiwix.org/content/talks_mul_all"/></entry></feed>`)
	rows, err := ParseKiwix(body)
	if err != nil || len(rows) != 3 || !slices.Equal(rows[0].Codes, []string{"en", "ar", "de", "es", "fa", "fr", "he", "zh"}) {
		t.Fatal(rows, err)
	}
	d, err := (Feed{ID: "kiwix"}).Distributions(body)
	if err != nil || len(d) != 3 || d[0].Aspect != "catalog" || d[0].Language != "mul" || d[2].Aspect != "catalog" || d[1].Aspect != "resource" || d[1].Language != "fr" {
		t.Fatal(d, err)
	}
}
