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
	for _, expected := range []int{1, 0} {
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

func TestSeedBatchValidation(t *testing.T) {
	seeds, err := parseSeeds(" Docs.example.org/a \r\n\nhttps://docs.example.org/a\nother.example.org/b")
	if err != nil || len(seeds) != 2 || seeds[1] != "https://other.example.org/b" {
		t.Fatal(seeds, err)
	}
	for _, bad := range []string{"example.org other.org", "one.org,https://two.org", "http://127.0.0.1"} {
		seeds, err = parseSeeds("valid.example.org\r\n\r\n" + bad)
		if len(seeds) != 0 || !errors.Is(err, invalidSeed(3)) {
			t.Fatal(seeds, err)
		}
	}
}

func TestSharedBuiltinSwitchDoesNotResumePausedTasks(t *testing.T) {
	pool := testdb.New(t)
	s := &Server{Pool: pool}
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config) VALUES ('webcrawl','webcrawl','test',false,'{}'),('directory','directory','dir',true,'{}')`)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/admin/collect", nil)
	r.PostForm = url.Values{"revision": {seedRevision(nil)}, "builtin_revision": {builtinRevision(false, false)}}
	if _, err := s.saveSeeds(r, nil, false); err != nil {
		t.Fatal(err)
	}
	var good bool
	if err := pool.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(enabled=(id='directory')) FROM sources WHERE id IN ('webcrawl','directory') AND config->>'no_builtin_seeds'='true'`).Scan(&good); err != nil || !good {
		t.Fatal(err, good)
	}
	r.PostForm.Set("builtin_mode", "on")
	if _, err := s.saveSeeds(r, nil, false); !errors.Is(err, errStaleSeeds) {
		t.Fatal(err)
	}
	r.PostForm.Set("builtin_revision", builtinRevision(true, true))
	if _, err := s.saveSeeds(r, []string{"https://example.org/"}, false); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*)=2 FROM sources WHERE id IN ('webcrawl','directory') AND config->>'no_builtin_seeds'='false'`).Scan(&good); err != nil || !good {
		t.Fatal(err, good)
	}
}
