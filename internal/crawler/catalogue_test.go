package crawler

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPublisherParsers(t *testing.T) {
	gz := func(data string) string {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(data))
		w.Close()
		return b.String()
	}
	for _, tc := range []struct{ page, body, want, category string }{
		{ocwBase + "6-006-intro/download/", `<title>Resources | Introduction to Algorithms | MIT OpenCourseWare</title><a href="ignored.zip"></a><div class="download-course-container"><a class="download-file" href="https://ocw.mit.edu/courses/6-006-intro/course.zip"></a><a class="download-file" href="https://ocw.mit.edu/courses/other/bad.zip"></a></div>`, "course.zip", "course"},
		{mapIndex + "10m_physical/", `<ListBucketResult><Contents><Key>10m_physical/ne_10m_lakes.zip</Key></Contents><Contents><Key>10m_physical/../ne_10m_roads.zip</Key></Contents></ListBucketResult>`, "ne_10m_lakes.zip", "dataset"},
		{gameFiles, `<a href="0ad-0.28.0-win64.exe"></a><a href="0ad-0.28.0-win64.exe.sha1sum"></a>`, "0ad-0.28.0-win64.exe", "game"},
		{films, `<a href="ED_1024.avi"></a><a href="another.mp4"></a>`, "ED_1024.avi", "video"},
		{soundtrack, `[{"type":"file","name":"Alba.ogg","download_url":"` + musicFiles + `Alba.ogg"},{"type":"file","name":"Tune.ogg","download_url":"https://example.org/Tune.ogg"}]`, "Alba.ogg", "music"},
		{ubuntu + "24.04/", `<a href="ubuntu-24.04.2-desktop-amd64.iso"></a><a href="../ubuntu-26.04-desktop-amd64.iso"></a><a href="https://elsewhere.org/ubuntu-24.04-server-amd64.iso"></a><a href="ubuntu-24.04-server-amd64.iso?next=http://evil"></a><a href="ubuntu-24.04.2-desktop-amd64.iso"></a>`, "ubuntu-24.04.2-desktop-amd64.iso", "software"},
		{gnu + "make/", `<a href="make-4.4.tar.gz"></a><a href="make-4.4.tar.gz.sig"></a><a href="bad.zip"></a>`, "make-4.4.tar.gz", "sourcecode"},
		{flatIndex, gz(`<components><component type="desktop-application"><id>org.kde.krita</id><name>Krita</name><project_license>GPL-3.0-only</project_license><bundle>app/org.kde.krita/x86_64/stable</bundle></component><component type="desktop-application"><id>org.example.test</id><name>Test</name><project_license>Proprietary</project_license><bundle>app/org.example.test/x86_64/stable</bundle></component></components>`), "org.kde.krita.flatpakref", "software"},
		{yale, `<table><tr><td class="views-field-title-1"><a href="/economics/econ-252">Financial Markets</a><a href=".bad.test/a.zip">Bad</a></td></tr></table>`, "econ-252", "course"},
		{standard, `<li typeof="schema:Book" about="/ebooks/author/novel"><a property="schema:url"><span property="schema:name">Classic</span></a></li>`, "author/novel", "book"},
		{"https://api.github.com/repos/localsend/localsend/releases/latest", `{"assets":[{"browser_download_url":"https://github.com/localsend/localsend/releases/download/v1/LocalSend.apk","state":"uploaded","size":32000},{"browser_download_url":"https://github.com/fork/localsend/releases/download/v1/LocalSend.apk","state":"uploaded","size":32000},{"browser_download_url":"https://github.com/localsend/localsend/releases/download/v1/debug.zip","state":"uploaded","size":32000}]}`, "LocalSend.apk", "software"},
		{siteRoots[0], `<a href="/app.apk">免费下载</a><a href="https://other.test/file.apk">Free download</a><a href="/crack.exe">Free download</a><a href="/trial.exe">免费试用</a>`, "app.apk", "software"},
		{goDL, `[{"stable":true,"files":[{"filename":"go1.24.1.linux-amd64.tar.gz"},{"filename":"../tool.zip"}]},{"stable":true,"files":[{"filename":"go1.23.linux-amd64.tar.gz"}]}]`, "go1.24.1.linux-amd64.tar.gz", "software"},
		{fedora, `[{"link":"https://download.fedoraproject.org/pub/fedora/linux/releases/42/Workstation/x86_64/iso/Fedora-Desktop.iso"},{"link":"https://ftp.example.org/Fedora-Desktop.iso"}]`, "Fedora-Desktop.iso", "software"},
		{cran, gz("Package: aaa\nVersion: 1.1\nLicense: MIT + file LICENSE\n\nPackage: bbb\nVersion: 2.1\nLicense: restricted\n\nPackage: ../ccc\nVersion: 3.1\nLicense: GPL-3\n"), "aaa_1.1.tar.gz", "sourcecode"},
		{rfcs, "9200 Some standard. J. Smith. (Format: TXT, PDF, XML)\n\n9201 Not published. (Format: TXT)\n", "rfc9200.pdf", "document"},
		{openStax, `{"items":[{"title":"Biology","book_state":"live","meta":{"html_url":"https://openstax.org/details/books/biology"},"high_resolution_pdf_url":"https://assets.openstax.org/oscms-prodcms/media/documents/Biology.pdf"},{"title":"Draft","book_state":"draft","meta":{"html_url":"https://openstax.org/details/books/math"},"high_resolution_pdf_url":"https://assets.openstax.org/oscms-prodcms/media/documents/Draft.pdf"}]}`, "Biology.pdf", "book"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			u, _ := url.Parse(tc.page)
			l, err := readCatalogue(u, []byte(tc.body))
			if err != nil || len(l.items) != 1 || !strings.HasSuffix(l.items[0].ItemKey, tc.want) || l.items[0].Meta.UpstreamType != "release:"+tc.category {
				t.Fatalf("unexpected catalogue %v %v", l.items, err)
			}
		})
	}
}

func TestPublisherRotation(t *testing.T) {
	now := time.Now()
	v := visits{ubuntu: {Children: []string{"28.04/", "../../", "//evil.invalid/", "28.04/", "24.04/?foo"}}, "https://example.org/": {Children: []string{"malicious/"}}}
	pages := v.pages()
	if !slices.Contains(pages, ubuntu+"28.04/") || len(pages) != len(officialPages())+1 {
		t.Fatalf("unexpected children %v", pages)
	}
	c := Crawler{exclude: []string{"ubuntu.com"}}
	urls, _, pending := c.duePages(v, now, 10)
	hosts := map[string]bool{}
	for _, u := range urls {
		if hosts[u.Host] || u.Host == "releases.ubuntu.com" {
			t.Fatal(u)
		}
		hosts[u.Host] = true
	}
	if len(hosts) != 10 || pending <= 10 {
		t.Fatal(hosts)
	}
	for _, p := range pages {
		v[p] = visit{Due: now.Unix() + 400}
	}
	urls, wake, pending := c.duePages(v, now, 20)
	if len(urls) > 0 || pending != 0 || wake.Unix() != now.Unix()+400 {
		t.Fatal(urls, wake)
	}
}

func TestPublisherCheckpoint(t *testing.T) {
	ctx := context.Background()
	c := Crawler{Pool: testdb.New(t)}
	raw := ubuntu + "24.04/"
	u, _ := url.Parse(raw)
	var b strings.Builder
	for i := 0; i < 125; i++ {
		fmt.Fprintf(&b, `<a href="ubuntu-24.04.%d-server-amd64.iso"></a>`, i)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))
	if _, err := c.Pool.Exec(ctx, `INSERT INTO publisher_manifests(url,digest,body) VALUES($1,$2,$3)`, raw, digest, []byte(b.String())); err != nil {
		t.Fatal(err)
	}
	out := publisherResult{u: u, state: visit{Digest: digest, Offset: 120}}
	if err := c.readPublisher(ctx, &out, time.Second); err != nil || out.requested || len(out.candidates) != 5 || out.state.Offset != 0 {
		t.Fatalf("cache %v %#v", err, out)
	}
	out.status = 200
	if err := c.observePublisher(ctx, out); err != nil {
		t.Fatal(err)
	}
	if err := c.observePublisher(ctx, out); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := c.Pool.QueryRow(ctx, "SELECT count(*) FROM sites s JOIN crawl_frontier f ON s.id=f.site_id WHERE s.resource_pages>0 AND f.state='done' AND f.http_status=200").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := c.Pool.Exec(ctx, `INSERT INTO sources(id,kind,name) VALUES('webcrawl','webcrawl','Web') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	p := ingest.New(c.Pool, ingest.Options{AutoPublish: true})
	x, err := p.Ingest(ctx, out.candidates[0])
	if err != nil || x.ResourceID == 0 {
		t.Fatal(err, x)
	}
	r := &sources.Result{Candidates: out.candidates}
	if err = c.skipIndexed(ctx, r); err != nil || len(r.Candidates) != 4 {
		t.Fatal(err, r.Stats)
	}
}

func TestPublisherThrottle(t *testing.T) {
	now := time.Now()
	out := publisherResult{requested: true, err: &fetch.Error{Kind: fetch.KindThrottled, RetryAfter: 40 * time.Second}}
	if !out.deferThrottle(now) || !out.state.Deferred || out.state.Due < now.Unix()+40 || out.state.Failures != 0 {
		t.Fatal(out)
	}
	out.err = &fetch.Error{Kind: fetch.KindRateLimited, Status: 429}
	if out.deferThrottle(now) {
		t.Fatal("server response must still count")
	}
}

func TestBookSubjectUpgrade(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write([]byte("Text#,Type,Issued,Title,Language,Authors,Subjects,LoCC,Bookshelves\n7,Text,1890,Title,en,Author,Detective fiction,,\n"))
	z.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "INSERT INTO publisher_manifests(url,digest,body) VALUES($1,$2,$3)", pgBooks, "test", buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	var cache BookSubjects
	const key = "https://www.gutenberg.org/ebooks/7"
	const old = "Project Gutenberg #7 · Author"
	for _, tc := range []struct{ key, desc, want string }{{key, old, old + " · Detective fiction"}, {key + "1", old, old}, {key, "Edited", "Edited"}, {key, old + " · Existing", old + " · Existing"}} {
		if got, err := cache.Enrich(ctx, tx, tc.key, tc.desc); err != nil || got != tc.want {
			t.Fatal(got, err)
		}
	}
}

func TestPublisherSkipPreservesOperatorRows(t *testing.T) {
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t)}
	u, _ := url.Parse("https://docs.example.org/archive/")
	out := publisherResult{u: u, state: visit{Due: time.Now().Add(time.Hour).Unix()}}
	if err := c.recordRobotsSkip(ctx, out); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := c.Pool.QueryRow(ctx, `SELECT state='skipped' AND error LIKE 'robots%' AND fetched_at IS NULL FROM crawl_frontier WHERE url=$1`, u.String()).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier SET state='queued',error='' WHERE url=$1`, u.String()); err != nil {
		t.Fatal(err)
	}
	if err := c.recordRobotsSkip(ctx, out); err != nil {
		t.Fatal(err)
	}
	if err := c.Pool.QueryRow(ctx, `SELECT state='queued' AND error='' FROM crawl_frontier WHERE url=$1`, u.String()).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestPublisherGateFailureAndRecovery(t *testing.T) {
	ctx := t.Context()
	c := Crawler{Pool: testdb.New(t)}
	u, _ := url.Parse("https://www.gov.cn/")
	out := publisherResult{u: u, state: visit{Due: time.Now().Add(time.Hour).Unix()}}
	check := func(condition string) {
		t.Helper()
		var ok bool
		if err := c.Pool.QueryRow(ctx, "SELECT "+condition+" FROM crawl_frontier WHERE url=$1", u.String()).Scan(&ok); err != nil || !ok {
			t.Fatal(condition, err)
		}
	}
	if err := c.recordGateFailure(ctx, out); err != nil {
		t.Fatal(err)
	}
	check("state='failed' AND error='robots fetch failed' AND fetched_at IS NULL")
	out.status = 200
	out.count = 5
	if err := c.observePublisher(ctx, out); err != nil {
		t.Fatal(err)
	}
	check("state='done' AND error='' AND found_links=5")
	out.count = 0
	out.status = 304
	if err := c.observePublisher(ctx, out); err != nil {
		t.Fatal(err)
	}
	check("found_links=5")
	out.status = 200
	if err := c.observePublisher(ctx, out); err != nil {
		t.Fatal(err)
	}
	check("found_links=0")
	if _, err := c.Pool.Exec(ctx, "UPDATE crawl_frontier SET state='queued' WHERE url=$1", u.String()); err != nil {
		t.Fatal(err)
	}
	if err := c.recordGateFailure(ctx, out); err != nil {
		t.Fatal(err)
	}
	check("state='queued' AND error=''")
}
