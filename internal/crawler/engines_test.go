package crawler

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestDirectoryIsolationAndDepth(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t), Cfg: Config{MaxDepth: 2}}
	base, _ := url.Parse("https://science.example/")
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`<title>Science institute</title><body>Public research about global ecosystems.
 <a href="/about">About</a><a href="/search?a=2">Search</a>
 <a href="https://other.example/projects">Projects</a>
 <a href="https://other.example/news">News</a>
 <a href="https://github.com/Org/Repo.git">Repo</a>
 <a href="https://github.com/org/repo/issues">Issues</a>
 <a href="https://ignore.example/" rel="nofollow">Skip</a>
 <a href="magnet:?xt=urn:btih:1111111111111111111111111111111111111111">file</a>
 <a href="https://pan.quark.cn/s/abcdef123456">share</a>
 <a href="https://dl.example/app.exe">download</a></body>`))
	if err != nil {
		t.Fatal(err)
	}
	if directoryQuality(readPage(doc), doc) < 30 || directoryQuality(pageMeta{Title: "Domain for sale"}, doc) != 0 {
		t.Fatal("quality")
	}
	for _, depth := range []int{0, 2} {
		out := directoryLinks{seen: map[string]bool{"science.example": true}}
		c.directoryLinks(doc, base, directoryEntry{Host: "science.example", Depth: depth}, &out)
		if len(out.pages) != 1 || len(out.projects) != 1 || out.projects[0] != "org/repo" || len(out.links) != 1-depth/2 {
			t.Fatalf("%+v", out)
		}
		if depth == 0 {
			if out.hosts[0] != "other.example" {
				t.Fatal(out.hosts)
			}
			if err = c.enqueueDirectory(ctx, out.links, "science.example", 2, 10); err != nil {
				t.Fatal(err)
			}
		}
		if _, err = c.Pool.Exec(ctx, `UPDATE sources SET enabled=true WHERE id='github'`); err != nil {
			t.Fatal(err)
		}
		c.queueRepos(ctx, "science.example", out.projects)
	}
	var ok bool
	if err = c.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM repo_discoveries)=1 AND NOT EXISTS(SELECT FROM repos) AND NOT EXISTS(SELECT FROM resources) AND NOT EXISTS(SELECT FROM resource_links) AND NOT EXISTS(SELECT FROM crawl_frontier)`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err = c.Pool.Exec(ctx, `UPDATE sources SET config='{"no_web_repos":true}' WHERE id='github'`); err != nil {
		t.Fatal(err)
	}
	c.queueRepos(ctx, "next.example", []string{"org/another"})
	if err = c.Pool.QueryRow(ctx, `SELECT count(*)=1 FROM repo_discoveries`).Scan(&ok); err != nil || !ok {
		t.Fatal("web permission ignored", err)
	}
}
func TestCustomDownloadScope(t *testing.T) {
	c := Crawler{allowedOrigins: map[string]bool{"https://files.example": true}, Cfg: Config{DownloadPaths: []string{"https://files.example/public/"}}}
	for _, raw := range []string{"https://files.example/public/a.exe", "https://evil.example/public/a.exe", "https://files.example/public/%2e%2e/b.exe", "https://files.example:8443/public/a.exe", "https://files.example/publicity/b.exe", "http://files.example/public/a.exe"} {
		u, _ := url.Parse(raw)
		if c.allowedDownload(u) != (raw == "https://files.example/public/a.exe") {
			t.Fatal(raw)
		}
	}
}
func TestLiveDirectory(t *testing.T) {
	if os.Getenv("LR_LIVE_DIRECTORY") != "1" {
		t.Skip("requires public network")
	}
	pool := testdb.New(t)
	ctx := t.Context()
	d := Directory{&Crawler{Pool: pool, Classify: &SiteClassifier{}, Fetch: fetch.New(pool, 2<<20, "LinkRadar/1.0", false), Cfg: Config{SitePages: 2, MaxDepth: 4}}}
	env := &sources.Env{Source: sources.Source{ID: "directory", PageBudget: 400, MaxConcurrency: 16, RequestIntervalMS: 2000}}
	for range 3 {
		r, e := d.Discover(ctx, env, "incremental", nil)
		if e != nil {
			t.Fatal(e)
		}
		t.Log(r.Notes)
	}
	var n, edges, resources int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM sites WHERE status='ok'),(SELECT count(*) FROM directory_frontier WHERE priority=2),(SELECT count(*) FROM resources)`).Scan(&n, &edges, &resources); err != nil || n <= 50 || edges == 0 || resources > 0 {
		t.Fatalf("sites %d edges %d resources %d %v", n, edges, resources, err)
	}
	t.Log(n, edges, resources)
}

func TestRepoQueueUsesLastSlotForANewName(t *testing.T) {
	ctx := t.Context()
	c := &Crawler{Pool: testdb.New(t)}
	_, err := c.Pool.Exec(ctx, `UPDATE sources SET enabled=true WHERE id='github';
	 INSERT INTO repo_discoveries(full_name,discovered_from)
	 SELECT 'already/'||n,'first.example' FROM generate_series(1,49999) n`)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.queueRepos(ctx, "second.example", []string{"already/1", "zz/project", "zz/project"}); err != nil {
		t.Fatal(err)
	}
	var ok bool
	err = c.Pool.QueryRow(ctx, `SELECT count(*)=50000 AND count(*) FILTER (WHERE discovered_from='second.example' AND full_name='zz/project')=1 FROM repo_discoveries`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("duplicate used the remaining admission slot: %v", err)
	}
}
