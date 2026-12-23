package web

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestSeedAppendDoesNotClobberOrResume(t *testing.T) {
	pool := testdb.New(t)
	s := &Server{Pool: pool}
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config) VALUES ('webcrawl','webcrawl','test',false,'{"no_extract":true}')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"http://localhost/", "http://127.0.0.1/", "https://site.test:9000/", "https://name:pass@site.test/", "file:///folder"} {
		if _, err := parseSeeds(v); err == nil {
			t.Fatal("unexpected seed", v)
		}
	}
	req := httptest.NewRequest("POST", "/admin/add-site", nil)
	in, err := parseSeeds("Docs.Example.org/help")
	if err != nil || len(in) != 1 {
		t.Fatal(in, err)
	}
	for _, expected := range []bool{true, false} {
		if ok, err := s.saveSeeds(req, in, true); ok != expected || err != nil {
			t.Fatal(ok, err)
		}
	}
	req.PostForm = url.Values{"revision": {seedRevision(nil)}}
	if _, err := s.saveSeeds(req, []string{}, false); !errors.Is(err, errStaleSeeds) {
		t.Fatal(err)
	}
	var good bool
	if err := pool.QueryRow(ctx, `SELECT NOT enabled AND config->>'no_extract'='true' AND config->'seeds'='["https://docs.example.org/help"]'::jsonb FROM sources WHERE id='webcrawl'`).Scan(&good); err != nil || !good {
		t.Fatal(good, err)
	}
	if _, err := parseSeeds(strings.Repeat("a", 2100) + ".net"); err == nil {
		t.Fatal("oversized seed")
	}
}
