package search

import (
	"errors"
	"strings"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/devin740/LinkRadar/migrations"
)

func TestSavedCriteriaValidation(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	if _, err := db.Exec(ctx, `INSERT INTO admin_users(username,password_hash) VALUES ('alice','unused');
 INSERT INTO categories(slug,name) VALUES ('cat-a','重名'),('cat-b','重名');
 INSERT INTO sources(id,kind,name) VALUES ('fixture-origin','rss','测试来源')`); err != nil {
		t.Fatal(err)
	}
	opts, err := LoadSavedOptions(ctx, db, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []Filter{
		{Category: "invalid"}, {Category: "重名"}, {Category: "paper,missing"}, {Category: "paper,"},
		{Category: "adult"}, {ResourceLanguage: "fake"}, {OriginSource: "web:missing.test"},
		{Provider: "missing"}, {Check: "bad"}, {Level: "unknown"}, {Days: -1}, {Days: 3651},
		{Tag: "missing-tag"}, {Region: "unknown-place"}, {Year: "202x"}, {Format: "unknown-format"},
		{Query: "https://example.org"}, {Query: "secret=abc"}, {Query: strings.Repeat("词", 61)},
	} {
		if f.Query == "" {
			f.Query = "机器学习"
		}
		if _, _, err := PreviewSaved(ctx, db, true, opts, f); !errors.Is(err, ErrCriteria) {
			t.Fatalf("preview accepted invalid filter %+v, err=%v", f, err)
		}
		if err := Save(ctx, db, true, SavedChange{Admin: 1, Action: "create", Filter: f}); !errors.Is(err, ErrCriteria) {
			t.Fatalf("save accepted invalid filter %+v, err=%v", f, err)
		}
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM saved_searches").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid subscriptions persisted: %d, %v", count, err)
	}
	f, _, err := PreviewSaved(ctx, db, true, opts, Filter{
		Query: "机器学习", Category: "论文,报告", OriginSource: "测试来源", Provider: "夸克网盘", Check: "需要提取码", ResourceLanguage: "中文",
	})
	if err != nil || f.Category != "paper,report" || f.OriginSource != "fixture-origin" || f.Provider != "quark" || f.Check != "needs_code" || f.ResourceLanguage != "zh" {
		t.Fatalf("bad label conversion: %+v %v", f, err)
	}
	// Preserve the file-section and video format values accepted by older clients.
	for _, f := range []Filter{
		{Query: "manual", Category: "material,dataset,os-image,source-archive,binary-archive,other,uncategorized"},
		{Query: "manual", Category: "video", Genre: "剧情", Year: "2025", Format: "4K", Days: 7, ResourceLanguage: "en"},
	} {
		if err := Save(ctx, db, true, SavedChange{Admin: 1, Action: "create", Filter: f}); err != nil {
			t.Fatalf("valid legacy filter %+v rejected: %v", f, err)
		}
	}
}

func TestSavedPreviewUsesVisibleMatches(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO admin_users(username,password_hash) VALUES ('alice','unused')`)
	exec(`INSERT INTO resources(title,category,origin_source,search_tsv,tags)
 SELECT '机器学习 '||n,'paper','web:www.example.test',array_to_tsvector($1::text[]),ARRAY['研究生','人工智能','2025','PDF','自定义']
 FROM generate_series(1,10) n`, textsearch.DocTokens("机器学习"))
	exec(`UPDATE resources SET category='report' WHERE id=2;
 UPDATE resources SET origin_source='other' WHERE id=3;
 UPDATE resources SET content_updated_at=now()-interval '1 month' WHERE id=4;
 UPDATE resources SET status='pending' WHERE id=5;
 UPDATE resources SET tags=ARRAY['小学'] WHERE id=6;
 INSERT INTO resource_languages(resource_id,codes) SELECT id,ARRAY[CASE WHEN id=7 THEN 'en' ELSE 'zh' END] FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 SELECT id,'quark',id::text,'fixture','fixture',CASE WHEN id=8 THEN 'unchecked' WHEN id=9 THEN 'invalid' ELSE 'valid' END FROM resources;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_state)
 VALUES (1,'quark','duplicate','fixture','fixture','valid'),(8,'direct','other','fixture','fixture','valid');
 INSERT INTO resource_content_flags(resource_id,rating) VALUES (10,'sensitive')`)
	opts, err := LoadSavedOptions(ctx, db, true)
	if err != nil {
		t.Fatal(err)
	}
	filter := Filter{Public: true, Query: "机器学习", Category: "论文", Provider: "夸克网盘", OriginSource: "web:www.example.test",
		Level: "研究生", Genre: "人工智能", Tag: "自定义", Year: "2025", Format: "PDF", ResourceLanguage: "中文", Check: "有效", Days: 7}
	canonical, n, err := PreviewSaved(ctx, db, true, opts, filter)
	if err != nil || n != 1 {
		t.Fatalf("visible preview = %d, err=%v", n, err)
	}
	if list, err := List(ctx, db, true, canonical); err != nil || list.Total != n || len(list.Cards) != 1 || list.Cards[0].ID != 1 {
		t.Fatalf("local rerun differs: %+v, %v", list, err)
	}
	if err := Save(ctx, db, true, SavedChange{Admin: 1, Action: "create", Filter: filter}); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM saved_matches WHERE resource_id=1 AND NOT notified AND NOT unread AND matched_at IS NOT NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("silent baseline: %d %v", n, err)
	}
	filter.Check = ""
	if _, n, err := PreviewSaved(ctx, db, true, opts, filter); err != nil || n != 2 {
		t.Fatalf("default visibility includes invalid link or duplicate: %d %v", n, err)
	}
	filter.Check = "invalid"
	if _, n, err := PreviewSaved(ctx, db, true, opts, filter); err != nil || n != 1 {
		t.Fatalf("explicit invalid filter: %d %v", n, err)
	}
	exec(`DELETE FROM saved_dirty;
 UPDATE resource_languages SET codes=ARRAY['zh'] WHERE resource_id=7;
 UPDATE resources SET origin_source='web:www.example.test' WHERE id=3;
 DELETE FROM resource_content_flags WHERE resource_id=10`)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM saved_dirty WHERE resource_id IN (3,7,10)").Scan(&n); err != nil || n != 3 {
		t.Fatalf("missing dirty notifications for language, origin or visibility: %d %v", n, err)
	}
}

func TestSavedMigrationRepairsOnlyUniqueLabels(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	// Recreate the old columns/triggers in this throwaway database.
	if _, err := db.Exec(ctx, `ALTER TABLE saved_matches DROP COLUMN matched_at;
 DROP TRIGGER saved_language ON resource_languages;
 DROP TRIGGER saved_content ON resource_content_flags;
 INSERT INTO admin_users(username,password_hash) VALUES ('alice','unused');
 INSERT INTO categories(slug,name) VALUES ('a1','重名'),('a2','重名');
 INSERT INTO resources(title,category,search_tsv) VALUES ('alpha','paper',to_tsvector('simple','alpha'));
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri) VALUES (1,'quark','1','fixture','fixture');
 INSERT INTO saved_searches(owner,name,keyword,criteria)
 SELECT 1,c,'alpha',jsonb_build_object('ts','alpha','cat',c,'provider','','check','') FROM unnest(ARRAY['论文','paper','重名','bad']) c;
 INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
 SELECT id,revision,1,true,true FROM saved_searches WHERE name='paper'`); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0073_saved_searches.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	var n int
	err = db.QueryRow(ctx, `SELECT count(*) FROM saved_searches s LEFT JOIN saved_matches m ON m.subscription=s.id AND m.revision=s.revision
 WHERE (s.name='论文' AND s.criteria->>'cat'='paper' AND m.matched_at IS NOT NULL AND NOT m.unread AND NOT m.notified)
 OR (s.name='paper' AND s.revision=1 AND m.matched_at IS NULL AND m.unread AND m.notified)
 OR (s.name IN ('重名','bad') AND s.criteria->>'cat'=s.name AND s.revision=1 AND m.receipt IS NULL)`).Scan(&n)
	if err != nil || n != 4 {
		t.Fatalf("migration changed or failed to repair subscriptions: %d %v", n, err)
	}
}
