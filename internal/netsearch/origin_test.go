package netsearch

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

func TestOriginFreshEvidence(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources (id,kind,name,enabled,config) VALUES
	('webcrawl','webcrawl','web',true,'{"exclude_hosts":["excluded.example","sharejson.net"]}');
	INSERT INTO sites(host,url,status) VALUES
	('open.example','https://open.example/','ok'),('excluded.example','https://excluded.example/','ok'),
	('hidden.example','https://hidden.example/','hidden'),('sharejson.net','https://sharejson.net/','ok');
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

func TestPublisherRoutingAndFreshFiles(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config) VALUES
	('webcrawl','webcrawl','crawler',true,'{"exclude_hosts":["python.org"]}');
	INSERT INTO sites(host,url,status) VALUES ('7-zip.org','https://www.7-zip.org/','hidden')`)
	if err != nil {
		t.Fatal(err)
	}
	html := `<a href="/curl-3.1.exe">curl Installer</a><a href="/curl-3.1.exe">dup</a><a href="/macos.dmg">Mac</a>`
	var calls atomic.Int32
	e := originEngine{publishers: true, read: func(_ context.Context, c *Client, u *url.URL) (*goquery.Document, error) {
		calls.Add(1)
		if c.Language != "" || u.RawQuery != "" || strings.Contains(u.Hostname(), "python.org") || strings.Contains(u.Hostname(), "7-zip.org") {
			t.Errorf("leak: %s", u)
		}
		return goquery.NewDocumentFromReader(strings.NewReader(html))
	}}
	p := NewPlan("curl", "zh", "", "", "")
	c := &Client{Pool: pool, Plan: &p}
	h, _, _, err := searchVariants(ctx, c, e, p)
	if err != nil || len(h) == 0 || len(h) != int(calls.Load()) || p.Language != "en" {
		t.Fatalf("calls %d results %d language %s err %v", calls.Load(), len(h), p.Language, err)
	}
	for _, v := range h {
		if !strings.Contains(v.Title, "curl") || len(v.Links) != 1 || !strings.HasSuffix(v.Links[0].URI, ".exe") {
			t.Fatal(v)
		}
	}
	html = `<a href="/macos.dmg">Mac</a>`
	if h, err = e.Search(ctx, c, "curl"); err != nil || len(h) > 0 {
		t.Fatal("stale Windows files", err)
	}
	calls.Store(0)
	if _, err = pool.Exec(ctx, `UPDATE sources SET config='{"no_builtin_seeds":true}'`); err != nil {
		t.Fatal(err)
	}
	if h, err = e.Search(ctx, c, "curl"); err != nil || len(h) > 0 || calls.Load() != 0 {
		t.Fatal("disabled builtins reached", err)
	}
}

func TestPublisherFileEvidence(t *testing.T) {
	u, _ := url.Parse("https://example.org/")
	d, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="big_buck_bunny_720p.mp4">mp4</a>
	<a href="ubuntu-24.04.1-amd64.iso.torrent">torrent</a>
	<a href="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&amp;dn=Ubuntu+24.04+arm64">magnet</a>`))
	for query, want := range map[string]int{"Big Buck Bunny": 1, "Ubuntu": 2, "Ubuntu 24.04 x64": 1, "Ubuntu 25.04": 0, "Ubuntu 24.04 arm64": 1} {
		if got := publisherFiles(u, d, query); len(got) != want {
			t.Errorf("%s got %d want %d", query, len(got), want)
		}
	}
}

func TestIndependentSourceRoutes(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,base_url,enabled,request_interval_ms) VALUES
	('webcrawl','webcrawl','crawler','',true,500),('desk','site','site','https://desk.example',true,3800);
	INSERT INTO resources(title,search_tsv) VALUES('library','library'::tsvector);
	INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) SELECT id,'direct','xyz','https://desk.example/old.zip','https://desk.example/old.zip' FROM resources;
	INSERT INTO link_occurrences(link_id,source_id,page_url,raw_uri) SELECT id,'desk',url,'https://desk.example/old.zip'
	FROM resource_links CROSS JOIN unnest(ARRAY['https://desk.example/release','https://desk.example/private?word=q','https://wrong.example/']) url`)
	if err != nil {
		t.Fatal(err)
	}
	e := originEngine{read: func(_ context.Context, c *Client, u *url.URL) (*goquery.Document, error) {
		if u.String() != "https://desk.example/release" || c.Interval < 3800*time.Millisecond {
			t.Errorf("wrong route %v %v", u, c.Interval)
		}
		return goquery.NewDocumentFromReader(strings.NewReader(`<h1>Library</h1><a href="/fresh.epub">download</a>`))
	}}
	c := &Client{Pool: pool}
	if h, err := e.Search(ctx, c, "library"); err != nil || len(h) != 1 || !strings.HasSuffix(h[0].Links[0].URI, "fresh.epub") {
		t.Fatal(h, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sources SET cooldown_until=now()+interval '1 hour' WHERE id='desk'`); err != nil {
		t.Fatal(err)
	}
	if h, err := e.Search(ctx, c, "library"); err != nil || len(h) != 0 {
		t.Fatal(h, err)
	}
}

func TestMovieMirrorTitlesAreDirectoryScoped(t *testing.T) {
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(`<a href="bbb_sunflower_1080p.mp4.zip">zip</a>`))
	for raw, n := range map[string]int{"https://mirror.clarkson.edu/blender/demo/movies/BBB/": 1, "https://example.org/": 0} {
		u, _ := url.Parse(raw)
		if len(publisherFiles(u, doc, "Big Buck Bunny")) != n {
			t.Fatal(raw)
		}
	}
}
