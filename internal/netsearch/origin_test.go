package netsearch

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

func TestOriginFreshEvidence(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources (id,kind,name,enabled,config) VALUES
	('webcrawl','webcrawl','web',true,'{"exclude_hosts":["excluded.example"]}');
	INSERT INTO sites(host,url,status) VALUES
	('open.example','https://open.example/','ok'),('excluded.example','https://excluded.example/','ok'),
	('hidden.example','https://hidden.example/','hidden'),('yunso.net','https://yunso.net/','ok');
	INSERT INTO crawl_frontier(url,host,state,http_status,origin_terms) SELECT url||'catalog',host,'done',200,
	array_to_tsvector(ARRAY['machine','learning']) FROM sites`)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	body := `<html lang="en"><h1>Machine Learning Handbook</h1><a href="/new.epub">EPUB</a><a href="/new.epub">EPUB</a></html>`
	e := originEngine{read: func(ctx context.Context, c *Client, u *url.URL) (*goquery.Document, error) {
		calls.Add(1)
		if u.String() != "https://open.example/catalog" || c.Language != "" {
			t.Errorf("unsafe destination %s / %q", u, c.Language)
		}
		if body == "" {
			return nil, errors.New("connection failed")
		}
		return goquery.NewDocumentFromReader(strings.NewReader(body))
	}}
	p := NewPlan("machine learning", "en", "en", "", "")
	c := &Client{Pool: pool, Plan: &p}
	h, _, _, err := searchVariants(ctx, c, e, p)
	if err != nil || len(h) != 1 || len(h[0].Links) != 1 || h[0].Title != "Machine Learning Handbook" || !strings.HasSuffix(h[0].Links[0].URI, "/new.epub") {
		t.Fatalf("hits=%+v err=%v", h, err)
	}
	body = `<h1>Machine Learning Handbook</h1>
	<a href="https://drive.google.com/file/d/1AbCdEfGhIjKlMnOp/view">Drive</a>
	<a href="https://www.dropbox.com/scl/fi/abc123xyz/file.zip?rlkey=x">Dropbox</a>
	<a href="https://mega.nz/folder/AbCdEfGh#KeyKeyKey123">MEGA</a>
	<a href="ed2k://|file|Machine.Learning.mkv|1234567890|0123456789ABCDEF0123456789ABCDEF|/">ed2k</a>
	<a href="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&amp;dn=Machine+Learning">Magnet</a>`
	h, _, _, err = searchVariants(ctx, c, e, p)
	if err != nil || len(h) != 1 || len(h[0].Links) != 5 {
		t.Fatalf("multi-provider: %v %v", h, err)
	}
	body = `<h1>Machine Learning Handbook</h1><a href="/unverified.pdf">PDF</a>`
	if h, _, _, err = searchVariants(ctx, c, e, p); err != nil || len(h) != 0 {
		t.Fatalf("stale evidence %+v %v", h, err)
	}
	body = ""
	if h, _, _, err = searchVariants(ctx, c, e, p); err == nil || len(h) > 0 || calls.Load() != 4 {
		t.Fatalf("expected failed verification, calls=%d hits=%v err=%v", calls.Load(), h, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE sources SET enabled=false WHERE id='webcrawl'`); err != nil {
		t.Fatal(err)
	}
	if h, err = e.Search(ctx, c, "machine learning"); err != nil || len(h) > 0 || calls.Load() != 4 {
		t.Fatal("paused web crawler contacted")
	}
}
func TestOriginLanguages(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,name,kind,enabled) VALUES('webcrawl','web','webcrawl',true);
	INSERT INTO sites(host,url,status) VALUES ('library.example','https://library.example/','ok')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"吾輩は猫である", "机器学习入门", "Das Wörterbuch", "Открытые данные", "한글 사전", "Introducción al cálculo"} {
		_, err = pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,state,http_status,origin_terms)
		VALUES('https://library.example/book','library.example','done',200,array_to_tsvector($1::text[]))
		ON CONFLICT(url) DO UPDATE SET origin_terms=excluded.origin_terms`, textsearch.DocTokens(title))
		if err != nil {
			t.Fatal(err)
		}
		e := originEngine{read: func(context.Context, *Client, *url.URL) (*goquery.Document, error) {
			return goquery.NewDocumentFromReader(strings.NewReader("<h1>" + title + `</h1><a href="/book.epub">EPUB</a>`))
		}}
		p := NewPlan(title, "en", "", "", "")

		h, _, _, err := searchVariants(ctx, &Client{Pool: pool}, e, p)
		if err != nil || len(h) != 1 || h[0].Title != title {
			t.Errorf("%s hits=%+v %v", title, h, err)
		}
	}
}
