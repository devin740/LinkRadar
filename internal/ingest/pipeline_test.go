package ingest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func setup(t *testing.T) (*Pipeline, *pgxpool.Pool) {
	pool := testdb.New(t)
	p := New(pool, Options{AutoPublish: true, HideAdult: true})
	if err := p.ReloadRules(context.Background()); err != nil {
		t.Fatal(err)
	}
	return p, pool
}

func count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) int {
	var n int
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestIdempotentAndEquivalentForms(t *testing.T) {
	p, pool := setup(t)
	ctx := context.Background()
	c := Candidate{SourceID: "s1", ItemKey: "100", PageURL: "https://a.example/100", Title: "繁花 电视剧 第一季 4K",
		Links: []CandidateLink{{URI: "https://pan.baidu.com/s/1AbCdEf?pwd=x1y2"}, {URI: "https://pan.quark.cn/s/0a1b2c3d4e5f?entry=x"}}}
	r1, err := p.Ingest(ctx, c)
	if err != nil || r1.Status != "created" || r1.NewLinks != 2 {
		t.Fatalf("%+v %v", r1, err)
	}
	r2, err := p.Ingest(ctx, c)
	if err != nil || r2.Status != "unchanged" || r2.ResourceID != r1.ResourceID {
		t.Fatalf("second: %+v %v", r2, err)
	}
	// Equivalent raw form from another page and source -> same link, new occurrence, same resource.
	c3 := Candidate{SourceID: "s2", ItemKey: "x", PageURL: "https://b.example/x", Title: "Fanhua",
		Links: []CandidateLink{{URI: "https://pan.baidu.com/share/init?surl=AbCdEf"}}}
	r3, err := p.Ingest(ctx, c3)
	if err != nil || r3.ResourceID != r1.ResourceID || r3.NewLinks != 0 {
		t.Fatalf("third: %+v %v", r3, err)
	}
	if n := count(t, pool, `SELECT count(*) FROM resource_links`); n != 2 {
		t.Errorf("links=%d", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM link_occurrences`); n != 3 {
		t.Errorf("occurrences=%d", n)
	}
	if n := count(t, pool, `SELECT seen_count FROM link_occurrences WHERE source_id='s1' LIMIT 1`); n != 2 {
		t.Errorf("seen_count=%d", n)
	}
	var cat string
	pool.QueryRow(ctx, `SELECT category FROM resources WHERE id=$1`, r1.ResourceID).Scan(&cat)
	if cat != "tv" { // "电视剧" in the title: subcategory of 影视
		t.Errorf("category=%s", cat)
	}
}

func TestConcurrentWritersNoDuplicates(t *testing.T) {
	p, pool := setup(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := Candidate{SourceID: fmt.Sprintf("src%d", i%4), ItemKey: fmt.Sprintf("page%d", i%8), Title: "同一资源",
				Links: []CandidateLink{{URI: "magnet:?xt=urn:btih:C12FE1C06BBA254A9DC9F519B335AA7C1367A88A&tr=udp://t" + fmt.Sprint(i)},
					{URI: "https://pan.quark.cn/s/abcdef123456"}}}
			if _, err := p.Ingest(ctx, c); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM resource_links`); n != 2 {
		t.Errorf("links=%d", n)
	}
	if n := count(t, pool, `SELECT count(DISTINCT resource_id) FROM resource_links`); n != 1 {
		t.Errorf("resources owning links=%d", n)
	}
	// 8 distinct (source,page) pairs x 2 links.
	if n := count(t, pool, `SELECT count(*) FROM link_occurrences`); n != 16 {
		t.Errorf("occurrences=%d", n)
	}
}

func TestCodeConflictsKept(t *testing.T) {
	p, pool := setup(t)
	ctx := context.Background()
	link := "https://pan.baidu.com/s/1Conflict"
	p.Ingest(ctx, Candidate{SourceID: "a", ItemKey: "1", Title: "t", Links: []CandidateLink{{URI: link, Code: "aaaa"}}})
	p.Ingest(ctx, Candidate{SourceID: "b", ItemKey: "1", Title: "t", Links: []CandidateLink{{URI: link, Code: "bbbb"}}})
	p.Ingest(ctx, Candidate{SourceID: "c", ItemKey: "1", Title: "t", Links: []CandidateLink{{URI: link, Code: "bbbb"}}})
	if n := count(t, pool, `SELECT count(*) FROM link_codes`); n != 2 {
		t.Fatalf("codes=%d", n)
	}
	var code, src string
	pool.QueryRow(ctx, `SELECT share_code, code_source FROM resource_links`).Scan(&code, &src)
	if code != "bbbb" || src != "consensus" {
		t.Errorf("preferred %s/%s", code, src)
	}
	// Manual code is never replaced by later observations.
	pool.Exec(ctx, `UPDATE resource_links SET share_code='mmmm', code_source='manual'`)
	p.Ingest(ctx, Candidate{SourceID: "d", ItemKey: "1", Title: "t", Links: []CandidateLink{{URI: link, Code: "bbbb"}}})
	pool.QueryRow(ctx, `SELECT share_code FROM resource_links`).Scan(&code)
	if code != "mmmm" {
		t.Errorf("manual code overwritten: %s", code)
	}
}

func TestManualPriorityAndSuppression(t *testing.T) {
	p, pool := setup(t)
	ctx := context.Background()
	c := Candidate{SourceID: "dht", ItemKey: "h1", Title: "Some.Movie.2024.1080p", UpdateExisting: true,
		Meta:  Meta{UpstreamType: "movie"},
		Links: []CandidateLink{{URI: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"}}}
	r, _ := p.Ingest(ctx, c)
	// Admin edits title/category and locks them, and hides the resource.
	pool.Exec(ctx, `UPDATE resources SET title='人工标题', category='software', manual_locks='{title,category,status}', status='hidden' WHERE id=$1`, r.ResourceID)
	c.Title = "Some.Movie.2024.2160p.REMUX"
	c.Meta.UpstreamType = "tv_show"
	r2, err := p.Ingest(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var title, cat, status string
	pool.QueryRow(ctx, `SELECT title, category, status FROM resources WHERE id=$1`, r.ResourceID).Scan(&title, &cat, &status)
	if title != "人工标题" || cat != "software" || status != "hidden" || !r2.Hidden {
		t.Errorf("manual decisions overwritten: %s %s %s %+v", title, cat, status, r2)
	}
	// Suppressed link discovered on a new page creates a hidden resource, never published.
	pool.Exec(ctx, `INSERT INTO suppressions (provider, identity, reason) VALUES ('quark','deadbeef0001','admin_deleted')`)
	r3, _ := p.Ingest(ctx, Candidate{SourceID: "s9", ItemKey: "z", Title: "再次发现", Links: []CandidateLink{{URI: "https://pan.quark.cn/s/deadbeef0001"}}})
	pool.QueryRow(ctx, `SELECT status FROM resources WHERE id=$1`, r3.ResourceID).Scan(&status)
	if status != "hidden" {
		t.Errorf("suppressed link republished: %s", status)
	}
	// Adult content is classified into the 成人 category (shown or hidden by a setting at
	// display time), not hidden at ingest.
	r4, _ := p.Ingest(ctx, Candidate{SourceID: "dht", ItemKey: "h2", Title: "x", Meta: Meta{UpstreamType: "xxx"},
		Links: []CandidateLink{{URI: "magnet:?xt=urn:btih:1123456789abcdef0123456789abcdef01234567"}}})
	pool.QueryRow(ctx, `SELECT status, category FROM resources WHERE id=$1`, r4.ResourceID).Scan(&status, &cat)
	if status != "published" || cat != "adult" {
		t.Errorf("adult content: status=%s category=%s", status, cat)
	}
}

func TestRejectsInvalidLinksPerItem(t *testing.T) {
	p, _ := setup(t)
	res := p.IngestBatch(context.Background(), []Candidate{
		{SourceID: "a", ItemKey: "ok", Title: "ok", Links: []CandidateLink{{URI: "https://pan.quark.cn/s/aaaaaaaaaaaa"}, {URI: "javascript:alert(1)"}}},
		{SourceID: "a", ItemKey: "bad", Title: "bad", Links: []CandidateLink{{URI: "http://127.0.0.1/s/x"}}},
		{SourceID: "", ItemKey: "nosrc"},
	})
	if res[0].Status != "created" || len(res[0].RejectedLinks) != 1 {
		t.Errorf("%+v", res[0])
	}
	if res[1].Status != "rejected" {
		t.Errorf("%+v", res[1])
	}
	if res[2].Status != "failed" {
		t.Errorf("%+v", res[2])
	}
}

func TestSearchVectorWithoutDescription(t *testing.T) {
	p, pool := setup(t)
	r, err := p.Ingest(context.Background(), Candidate{SourceID: "s", ItemKey: "1", Title: "没有简介的资源", Links: []CandidateLink{{URI: "https://pan.quark.cn/s/aaaaaaaaaaaa"}}})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM resources WHERE id=$1 AND search_tsv @@ '''简介'''::tsquery`, r.ResourceID); n != 1 {
		t.Fatal("resource without description is not searchable")
	}
}

func TestResyncWithMetaIsUnchanged(t *testing.T) {
	p, _ := setup(t)
	ctx := context.Background()
	c := Candidate{SourceID: "dht", ItemKey: "h", Title: "Movie.2024.1080p", UpdateExisting: true,
		Meta:  Meta{Size: 12345, FilesCount: 2, UpstreamType: "movie", Upstream: "dht"},
		Links: []CandidateLink{{URI: "magnet:?xt=urn:btih:2123456789abcdef0123456789abcdef01234567"}}}
	if r, _ := p.Ingest(ctx, c); r.Status != "created" {
		t.Fatal(r.Status)
	}
	if r, _ := p.Ingest(ctx, c); r.Status != "unchanged" {
		t.Fatalf("identical re-sync reported %s", r.Status)
	}
	c.Meta.Size = 99999
	if r, _ := p.Ingest(ctx, c); r.Status != "updated" {
		t.Fatalf("real metadata change reported %s", r.Status)
	}
}

// A result whose title carries no type signal takes the category of the same work collected
// from a crawled site (matched by work name).
func TestSameWorkNameLendsCategory(t *testing.T) {
	p, pool := setup(t)
	ctx := context.Background()
	site := Candidate{SourceID: "categorylist", ItemKey: "9", PageURL: "https://x.example/9", Title: "长安的荔枝[全集]", SourceCategory: "电视剧/影视",
		Links: []CandidateLink{{URI: "https://pan.baidu.com/s/1siteLINK9"}}}
	if _, err := p.Ingest(ctx, site); err != nil {
		t.Fatal(err)
	}
	r, err := p.Ingest(ctx, Candidate{SourceID: "search-diskjson", ItemKey: "m-1", PageURL: "search-diskjson:m-1", Title: "长安的荔枝",
		Links: []CandidateLink{{URI: "https://pan.quark.cn/s/0f0f0f0f0f0f"}}})
	if err != nil {
		t.Fatal(err)
	}
	var cat, key string
	pool.QueryRow(ctx, `SELECT category, name_key FROM resources WHERE id=$1`, r.ResourceID).Scan(&cat, &key)
	if cat != "tv" || key != "长安的荔枝" {
		t.Fatalf("category=%s name_key=%s", cat, key)
	}
	// without a library match the same kind of title stays uncategorized
	r2, _ := p.Ingest(ctx, Candidate{SourceID: "search-diskjson", ItemKey: "m-2", PageURL: "search-diskjson:m-2", Title: "无名之作",
		Links: []CandidateLink{{URI: "https://pan.quark.cn/s/1e1e1e1e1e1e"}}})
	pool.QueryRow(ctx, `SELECT category FROM resources WHERE id=$1`, r2.ResourceID).Scan(&cat)
	if cat != "uncategorized" {
		t.Fatalf("unmatched title classified as %s", cat)
	}
}

// Real titles from crawled sites and aggregate-search results against the shipped rule set.
func TestShippedRulesOnRealTitles(t *testing.T) {
	p, _ := setup(t)
	eng := p.Engine()
	cases := []struct {
		title, hint, want string
	}{
		{"中国漫画", "", "comic"},
		{"半小时漫画合集(30册)", "", "comic"},
		{"《被一见钟情后！》作者：肚子空空M.txt", "", "novel"},
		{"寻妻路上（149集）", "短剧", "shortdrama"},
		{"[恋爱漫画家][2021][全集][日剧]", "", "tv"},
		{"繁花 电视剧 第一季 4K", "", "tv"},
		{"狗剩快跑[全集]", "电视剧/影视", "tv"},
		{"奥本海默 BD国语中字", "电影/影视", "movie"},
		{"猫和老鼠：星盘奇缘 蓝光原盘REMUX 国英双音轨", "", "movie"},
		{"《GTA6》PC移植版v1.0.2.1（xbox移植）【208GB】", "", "game"}, // PC and Xbox signals: subtype unclear
		{"Adobe Photoshop 2025 v26.1 Windows", "", "windows"},
	}
	for _, c := range cases {
		var hints []string
		if c.hint != "" {
			hints = []string{c.hint}
		}
		if r := eng.Classify(classify.Input{Title: c.title, SourceHints: hints}); r.Category != c.want {
			t.Errorf("%s -> %s %v, want %s", c.title, r.Category, r.Scores, c.want)
		}
	}
}

func TestRepeatedPromoDoesNotPublishEmptyResource(t *testing.T) {
	p, pool := setup(t)
	ctx := context.Background()
	var id int64
	for i := 0; i < 8; i++ {
		c := Candidate{SourceID: "web:example.org", ItemKey: fmt.Sprint(i), PageURL: fmt.Sprintf("https://example.org/%d", i), Title: "News",
			Links: []CandidateLink{{URI: "https://pan.quark.cn/s/0a1b2c3d4e5f"}}}
		if i == 7 {
			c.Links = append(c.Links, CandidateLink{URI: "https://gofile.io/d/hello"})
		}
		r, err := p.Ingest(ctx, c)
		if i == 0 {
			id = r.ResourceID
		}
		if err != nil || i < 7 && r.ResourceID != id || i == 7 && r.ResourceID == id {
			t.Fatalf("item %d %+v %v", i, r, err)
		}
	}
	if count(t, pool, "SELECT count(*) FROM resources") != 2 || count(t, pool, "SELECT count(*) FROM link_occurrences") != 9 {
		t.Fatal("missing evidence or dangling resource")
	}
}

func TestCompoundTorrentNameIsOnlyAHint(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	p := New(pool, Options{AutoPublish: true})
	if err := p.ReloadRules(ctx); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ file, want string }{
		{"alpine-standard-3.25.1-armv7.iso.torrent", "os-image"},
		{"01a21111-1111-7111-9912-7ff8cc8077e2.torrent", "uncategorized"},
	} {
		r, err := p.Ingest(ctx, Candidate{Title: fmt.Sprintf("Package %c", 'A'+i), SourceID: "fixture", ItemKey: tc.file, Links: []CandidateLink{{URI: "https://example.org/" + tc.file}}})
		if err != nil {
			t.Fatal(err)
		}
		var cat string
		var fetched bool
		if err = pool.QueryRow(ctx, `select category,meta ? 'metadata_fetched_at' from resources where id=$1`, r.ResourceID).Scan(&cat, &fetched); err != nil || cat != tc.want || fetched {
			t.Fatalf("file=%s category=%s fetched=%v error=%v", tc.file, cat, fetched, err)
		}
	}
}

// Run with the shipped rules and check the persisted search and language
// indexes. Title-only unit tests cannot detect a later override at ingestion.
func TestMultilingualPublication(t *testing.T) {
	p, pool := setup(t)
	for i, tc := range []struct{ title, category, lang string }{
		{"The Apartment D2 (anglais/Macintosh)", "macos", "en"},
		{"Charles Chaplin in Modern Times (Demo 1) (japonais/Macintosh)", "macos", "ja"},
		{"VBoxGuestAdditions_7.2.0_RC1.iso", "software", ""},
		{"高跟鞋 하이힐 (2014) 电影 夸克网盘资源", "movie", "ko"},
		{"Правила землепользования и застройки города", "document", "ru"},
		{"星の旅 第２３話", "tv", "ja"},
		{"Tesis doctoral en física", "paper", "es"},
		{"itwikisource-20261201-page.sql.gz", "dataset", ""},
		{"Données statistiques 2026.csv.gz", "dataset", "fr"},
	} {
		r, err := p.Ingest(t.Context(), Candidate{SourceID: "s1", ItemKey: fmt.Sprint(i), PageURL: fmt.Sprintf("https://a.example/%d", i), Title: tc.title, Links: []CandidateLink{{URI: fmt.Sprintf("https://pan.quark.cn/s/0a1b2c3d4e5%d", i)}}})
		if err != nil {
			t.Fatal(err)
		}
		var cat, lang string
		err = pool.QueryRow(t.Context(), `SELECT r.category,array_to_string(l.codes,',') FROM resources r JOIN resource_languages l ON l.resource_id=r.id
            WHERE r.id=$1 AND r.status='published' AND r.search_tsv<>''::tsvector`, r.ResourceID).Scan(&cat, &lang)
		if err != nil || cat != tc.category || lang != tc.lang {
			t.Errorf("%q: %s/%s, want %s/%s (%v)", tc.title, cat, lang, tc.category, tc.lang, err)
		}
	}
}

func TestOriginIndexAvailableToPreparedLookups(t *testing.T) {
	ctx := t.Context()
	_, pool := setup(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// A fixture is tiny. Disable the sequential path to check index eligibility.
	if _, err = tx.Exec(ctx, `SET LOCAL enable_seqscan=off; SET LOCAL plan_cache_mode=force_generic_plan; PREPARE lookup_test(text,text) AS `+lookupOrigin); err != nil {
		t.Fatal(err)
	}
	var plan []byte
	if err = tx.QueryRow(ctx, `EXPLAIN (FORMAT JSON) EXECUTE lookup_test('search-X','A')`).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plan), "resources_origin_idx") {
		t.Fatalf("origin index unavailable: %s", plan)
	}
}
