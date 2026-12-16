package crawler

import (
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"testing"
)

func TestOriginGuardAndIndex(t *testing.T) {
	for _, raw := range []string{"http://press.example/a", "https://press.example:4000/a", "https://name:pass@press.example/a", "https://127.0.0.1/", "https://press.example/a?token=secret", "https://press.example/token/abcd", "https://press.example/0123456789abcdef0123456789abcdef", "https://press.example/reader.pdf", "https://drive.google.com/file/d/abcdefghijklmnop/view", "https://other.example/a", "https://blocked.press.example/x"} {
		if OriginURL(raw, "press.example", []string{"blocked.press.example"}) != nil {
			t.Error(raw)
		}
	}
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t)}
	it := item{URL: "https://press.example/entry", Host: "press.example"}
	if _, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host) VALUES($1,$2)`, it.URL, it.Host); err != nil {
		t.Fatal(err)
	}
	for _, m := range []pageMeta{{H1: "日本語 入門"}, {Title: "other book"}} {
		if err := c.indexOrigin(ctx, it, m); err != nil {
			t.Fatal(err)
		}
		var hit bool
		if err := c.Pool.QueryRow(ctx, `SELECT origin_terms @@ $1::tsquery FROM crawl_frontier WHERE url=$2`, textsearch.ParseQuery("日本語").TSQuery(), it.URL).Scan(&hit); err != nil || hit != (m.H1 != "") {
			t.Fatal(hit, err)
		}
	}
}
