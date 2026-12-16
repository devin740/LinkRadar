package netsearch

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
)

func TestArchiveManifestAndLanguage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Values("Accept-Language"); len(v) != 1 || v[0] != "fr, *;q=0.5" {
			t.Errorf("unexpected languages: %q", v)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/advancedsearch.php":
			if !strings.HasPrefix(r.URL.Query().Get("q"), `title:"Ubuntu"`) {
				t.Errorf("query %v", r.URL.Query())
			}
			fmt.Fprint(w, `{"response":{"docs":[{"identifier":"../bad"},{"identifier":"sample"}]}}`)
		case "/metadata/sample":
			fmt.Fprint(w, `{"metadata":{"identifier":"sample","mediatype":"texts","title":"Ubuntu édition","licenseurl":"https://creativecommons.org/licenses/by-sa/4.0/"},"files":[
 {"name":"../secret.epub","source":"original"},{"name":"private.epub","source":"original","private":"true"},
 {"name":"thumb.epub","source":"derivative"},{"name":"docs/guide 1.epub","source":"original"}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Language: "fr-FR", Fetch: fetch.New(nil, 3<<20, "test", true)}
	var hits []Hit
	reports := Run(t.Context(), c, []Engine{archiveSearch{base: srv.URL}}, "Ubuntu", 6*time.Second, func(_ Engine, h []Hit, _ EngineReport) { hits = h })
	if len(hits) != 1 || hits[0].Title != "Ubuntu édition" || len(hits[0].Links) != 1 || hits[0].Links[0].URI != "https://archive.org/download/sample/docs/guide%201.epub" || c.Language != "fr-FR" {
		t.Fatalf("hits=%+v reports=%+v lang=%q", hits, reports, c.Language)
	}
}
func TestArchiveRejectsUnverifiedItems(t *testing.T) {
	var a archiveItem
	if err := json.Unmarshal([]byte(`{"metadata":{"identifier":"test","title":"example","mediatype":"movies"},"files":[{"name":"film.mp4","source":"original"}]}`), &a); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.hit("test"); ok {
		t.Fatal("missing license accepted")
	}
	a.Metadata.LicenseURL = "https://creativecommons.org/publicdomain/zero/1.0/"
	if _, ok := a.hit("wrong"); ok {
		t.Fatal("wrong item accepted")
	}
	a.Metadata.Restricted = json.RawMessage("true")
	if _, ok := a.hit("test"); ok {
		t.Fatal("restricted item accepted")
	}
}
