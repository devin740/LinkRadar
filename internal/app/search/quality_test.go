package search

import (
	"slices"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestPreviewCheckFollowsContentEdits(t *testing.T) {
	const title = "Public astronomy guide"
	for _, id := range []int64{1, 1 + int64(len(previewChecks)), 1} {
		if !previewTextAllowed(id, title, "", "", "") || previewTextAllowed(id, "untitled", "", "", "") ||
			previewTextAllowed(id, title, "adult", "", "") || !previewTextAllowed(id, title, "", "", "") {
			t.Fatalf("stale recommendation after content edit for %d", id)
		}
	}
}

func TestHomeSourceDiversityAndLegacySafety(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,origin_source,origin_key,category,meta)
 SELECT 'Course '||i,'webcrawl','https://campus.example/'||i,'course','{"upstream_type":"release:course"}' FROM generate_series(1,35)i;
 INSERT INTO resources(title,origin_source,origin_key,category,meta) VALUES
 ('Journal discovery','webcrawl','https://doi.org/10.1000/alpha','paper','{"upstream_type":"release:paper"}'),
 ('Blender Studio','webcrawl','https://software.example/app','software','{"upstream_type":"release:software"}'),
 ('SSNI-123','legacy','bad-1','movie','{}'),
 ('主播私密流出合集','legacy','bad-2','material','{}'),
 ('扫码领取资源','legacy','bad-3','software','{}'),
 ('old','legacy','bad-4','paper','{}'),
 ('e75ca70ce5825aac2b8518a8036bf10c','legacy','bad-5','paper','{}'),
 ('Trusted looking title','legacy','bad-6','adult','{}'),
 ('Magnet only','legacy','bad-7','book','{}');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,CASE WHEN title='Magnet only' THEN 'magnet' ELSE 'direct' END,id::text,'example','raw' FROM resources;
 INSERT INTO resources(title,origin_source,origin_key,category,created_at,content_updated_at)
 SELECT 'Burst '||i,'native-dht',i::text,'movie',now()+interval '1 hour',now()+interval '1 hour' FROM generate_series(1,2500)i;`)
	if err != nil {
		t.Fatal(err)
	}
	for _, sort := range []string{"language", "updated"} {
		for _, hide := range []bool{true, false} {
			l, err := List(ctx, db, hide, Filter{HomePreview: true, Group: sort == "language", Public: true, Sort: sort, PerPage: 12})
			if err != nil || len(l.Cards) != 12 {
				t.Fatalf("%s: %v %+v", sort, err, l)
			}
			heads := map[string]bool{}
			for i, c := range l.Cards {
				if i < 3 {
					heads[c.Category] = true
				}
				if c.Title != "Blender Studio" && c.Title != "Journal discovery" && !strings.HasPrefix(c.Title, "Course ") {
					t.Fatalf("unsafe preview: %q", c.Title)
				}
			}
			if len(heads) != 3 {
				t.Fatalf("publisher burst crowded out other sources: %v", heads)
			}
		}
	}
}

func TestIndependentRatingAndLockedCategories(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,category,manual_locks,meta) VALUES
 ('普通教育资源','course','{}','{}'),
 ('成人教育课程','course','{}','{}'),
 ('主播私密流出合集','movie','{category}','{}'),
 ('扫码领取资源','software','{category}','{}'),
 ('File collection','material','{category}','{"files":[{"path":"folder/SSNI-123.mp4"}]}'),
 ('Legacy NSFW title','movie','{}','{}');`)
	if err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 5; id++ {
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return ingest.UpdateSearchVector(ctx, tx, id) }); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		hide, public bool
		want         int
	}{{true, true, 2}, {false, true, 5}, {false, false, 6}} {
		got, err := List(ctx, db, tc.hide, Filter{Public: tc.public})
		if err != nil || got.Total != tc.want || len(got.Cards) != tc.want {
			t.Fatalf("visibility %+v: %v %+v", tc, err, got)
		}
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM resources r WHERE resource_content_visible(r,true)`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("SQL visibility %d %v", n, err)
	}
	if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE resources SET title='Open library' WHERE id=4"); err != nil {
			return err
		}
		return ingest.UpdateSearchVector(ctx, tx, 4)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM resources r WHERE resource_content_visible(r,true) AND category='software' AND 'category'=ANY(manual_locks)`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("correction did not clear the exclusion %d %v", n, err)
	}
}

func TestPaperRankingAndLanguageProvenance(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,description,category,origin_source,meta) VALUES
 ('中文研究方法与应用','DOAJ · 示例期刊','paper','webcrawl','{"languages":[{"aspect":"journal","source":"journal_language","language":"zh"}]}'),
 ('The theory of language','DOAJ · 示例期刊','paper','webcrawl','{"languages":[{"aspect":"resource","source":"publisher_catalogue","language":"zh"}]}'),
 ('The science of learning','Europe PMC · Example','paper','webcrawl','{"page_language":"fr","languages":[{"aspect":"resource","source":"publisher_catalogue","language":"zh"}]}');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id, CASE WHEN id=3 THEN 'europepmc' ELSE 'doi' END, id::text, 'example','example' FROM resources;
 INSERT INTO resources(title,category,origin_source) SELECT 'Archive '||i,'paper','native-dht' FROM generate_series(1,704)i;
 INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY['zh'] FROM resources;
 INSERT INTO resources(title,category) VALUES ('Other English paper','paper');`)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for p := 1; p <= 8; p++ {
		got, err := List(ctx, db, true, Filter{Public: true, Category: "paper", BrowseCategory: true, Sort: "language", ResourceLanguage: "zh", Language: "en", Group: true, PerPage: 100, Page: p})
		if err != nil || got.Total != 707 || len(got.Cards) != min(100, 707-(p-1)*100) {
			t.Fatalf("page %d: %v %+v", p, err, got)
		}
		for i, c := range got.Cards {
			if seen[c.ID] {
				t.Fatal("duplicate", c.ID)
			}
			seen[c.ID] = true
			if p == 1 && i == 0 && (c.ID != 1 || c.LanguageInfo.Title != "zh") {
				t.Fatalf("misplaced Chinese title: %+v", c)
			}
			switch c.ID {
			case 1, 2:
				if !slices.Equal(c.LanguageInfo.Journal, []string{"zh"}) || len(c.LanguageInfo.Document) > 0 {
					t.Errorf("journal label claimed document language: %+v", c)
				}
			case 3:
				if c.LanguageInfo.Title != "en" || c.LanguageInfo.Page != "fr" || !slices.Equal(c.LanguageInfo.Document, []string{"zh"}) {
					t.Errorf("missing provenance: %+v", c)
				}
			default:
				if p == 1 && i < 3 {
					t.Errorf("weak evidence ahead of publisher: %+v", c)
				}
			}
		}
	}
}

func TestRefinementsRespectOtherFieldsAcrossCategories(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,category,tags,search_tsv)
 SELECT 'Blender '||cat,cat,ARRAY['sample'],to_tsvector('simple','Blender') FROM unnest(ARRAY['paper','paper','book','adult','software'])cat;
 INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY[CASE WHEN category='software' THEN 'en' ELSE 'zh' END] FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri)
 SELECT id,'direct',id::text,'example','example' FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) VALUES(1,'direct','extra','example','example');`)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "Blender"} {
		got, err := List(ctx, db, true, Filter{Public: true, Category: "video", Query: q, ResourceLanguage: "zh", Tag: "sample", WithFacets: true})
		if err != nil || got.Total != 0 || len(got.Categories) != 2 || got.Categories[0].Slug != "document" || got.Categories[0].Count != 2 || got.Categories[1].Slug != "book" || !slices.Equal(got.Providers, []string{"direct"}) {
			t.Fatalf("%q alternatives: %v %+v", q, err, got)
		}
	}
}

func TestPublisherHostsUseReferringPageAndMatchingMirror(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,origin_source,origin_key) VALUES
 ('First publisher','web:publisher.example','source-1'),
 ('Mirror','webcrawl','https://files.example/owner'),
 ('Unrelated','webcrawl','unrelated'),
 ('Search only','search-evidence','q');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'direct',id::text,'example','example',CASE WHEN id=2 THEN 'unchecked' ELSE 'valid' END FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 VALUES(2,'direct','valid-elsewhere','example','raw','valid');
 INSERT INTO link_occurrences(link_id,source_id,page_url,raw_uri) VALUES
 (2,'webcrawl','https://www.publisher.example/item/2','raw'),
 (2,'webcrawl','https://publisher.example/item/2/another-page','raw'),
 (3,'webcrawl','https://unrelated.example/item/3','raw'),
 (4,'search-evidence','https://publisher.example/item/4','raw'),
 (5,'webcrawl','https://unrelated.example/item/5','raw');`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		check string
		want  int
	}{{"", 2}, {"valid", 1}, {"unchecked", 1}} {
		got, err := List(ctx, db, true, Filter{PublisherHosts: []string{"www.publisher.example", ""}, Check: tc.check, Public: true, BrowseCategory: true, Sort: "new"})
		if err != nil || got.Total != tc.want || len(got.Cards) != tc.want {
			t.Fatalf("%q: %v %+v", tc.check, err, got)
		}
		for _, c := range got.Cards {
			if c.ID > 2 {
				t.Errorf("leaked unrelated resource: %d", c.ID)
			}
		}
	}
}

func TestLegacyTitleAndArchiveFallbacks(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO resources(title,category,meta) VALUES
 ('SQL Server SSIS 123 tutorial','software','{}'),
 ('成人教育课程','course','{}'),
 ('ＳＳＩＳ－１２３','movie','{}'),
 ('主播私密流出合集','movie','{}'),
 ('Legacy adult','movie','{"upstream_type":"xxx"}'),
 ('扫码领取资源','book','{}')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		hide bool
		want int
	}{{true, 2}, {false, 5}} {
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM resources r WHERE resource_content_visible(r,$1)`, tc.hide).Scan(&n); err != nil || n != tc.want {
			t.Fatalf("SQL compatibility: %d %v", n, err)
		}
	}
	_, err = db.Exec(ctx, `INSERT INTO resources(title,category,meta) VALUES
 ('Legacy archive','movie','{"files":[{"path":"folder/SSNI-123.mp4"}]}'),
 ('Legacy sample','movie','{"file_profile":{"representative":"SSNI-123.mp4"}}')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, home := range []bool{true, false} {
		got, err := List(ctx, db, true, Filter{Public: true, Group: true, HomePreview: home})
		if err != nil || len(got.Cards) != 2 {
			t.Fatalf("preview=%v: %v %+v", home, err, got)
		}
	}
}
