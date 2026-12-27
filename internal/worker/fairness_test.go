package worker

import (
	"context"
	"errors"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestDueHostsAndManualPriority(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.Exec(ctx, `INSERT INTO resources(title,name_key) VALUES ('test','test');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,manual_check_at)
 SELECT (SELECT id FROM resources LIMIT 1),'direct',i::text,'https://'||case when i=6 then 'other' else 'mirror' end||'.example/'||i||'.zip','',CASE WHEN i=7 THEN now() END FROM generate_series(1,7)i`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, dueChecksSQL, []string{"direct"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var d dueLink
		if err = rows.Scan(&d.id, &d.provider, &d.url, &d.raw, &d.code); err != nil {
			t.Fatal(err)
		}
		got = append(got, d.url)
	}
	if rows.Err() != nil || len(got) != 3 || got[0] != "https://mirror.example/7.zip" || got[1] != "https://mirror.example/1.zip" || got[2] != "https://other.example/6.zip" {
		t.Fatal(got, rows.Err())
	}
}

func TestDueProvidersSurviveOlderBacklog(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.Exec(ctx, `INSERT INTO resources(title,name_key) VALUES ('test','test');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_due_at)
 SELECT (SELECT id FROM resources LIMIT 1),'quark',i::text,'https://pan.quark.cn/s/'||i,'',now()-interval '2 days' FROM generate_series(1,500)i;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_due_at)
 SELECT (SELECT id FROM resources LIMIT 1),'direct',i::text,'https://h'||i||'.example/a.zip','',now()-interval '1 day' FROM generate_series(1,50)i;
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_due_at)
 SELECT (SELECT id FROM resources LIMIT 1),'baidu','new','https://pan.baidu.com/s/new','',now()-interval '5 minutes'`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, dueChecksSQL, []string{"quark", "direct", "baidu"}, 6)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var d dueLink
		if err = rows.Scan(&d.id, &d.provider, &d.url, &d.raw, &d.code); err != nil {
			t.Fatal(err)
		}
		counts[d.provider]++
	}
	if rows.Err() != nil || counts["baidu"] != 1 || counts["direct"] < 1 || counts["quark"] < 1 || counts["quark"]+counts["direct"]+counts["baidu"] != 6 {
		t.Fatal(counts, rows.Err())
	}
}

func TestBootstrapCooldown(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	rt := New(db, &config.Config{})
	_, err := db.Exec(ctx, `insert into sources(id,kind,name,consecutive_failures) values('test-dht','native_dht','fixture',8)`)
	if err != nil {
		t.Fatal(err)
	}
	rt.finishRun(ctx, 0, sources.Source{ID: "test-dht", Kind: "native_dht", CooldownSeconds: 300}, "incremental", &sources.Result{ZeroReason: sources.ZeroNetwork}, errors.New("no replies"))
	var ok bool
	if err := db.QueryRow(ctx, `select cooldown_until between now()+interval '29 minutes' and now()+interval '31 minutes' from sources where id='test-dht'`).Scan(&ok); err != nil || !ok {
		t.Fatal(err, ok)
	}
}

func TestHarvestScriptRotation(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	for _, term := range []string{"Ubuntu", "한국어", "书籍", "教程", "音乐", "电影", "课程", "软件"} {
		if _, err := db.Exec(ctx, `INSERT INTO harvest_topics(query_key,keyword,origin,pack_version) VALUES ($1,$2,'seed',$3)`, topicKey(term), term, packVersion); err != nil {
			t.Fatal(err)
		}
	}
	got, err := rt.pickHarvestTopics(ctx, 3, nil)
	if err != nil || len(got) != 3 {
		t.Fatal(got, err)
	}
	seen := map[string]bool{}
	for _, kw := range got {
		seen[kw] = true
		rt.harvestDone(ctx, kw, 0)
	}
	if !seen["Ubuntu"] || !seen["한국어"] {
		t.Fatal(got)
	}
	next, err := rt.pickHarvestTopics(ctx, 1, []string{"manual"})
	if err != nil || len(next) != 1 || next[0] != "manual" {
		t.Fatal(next, err)
	}
}

func TestPackUpgrade(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	_, err := db.Exec(ctx, `INSERT INTO harvest_topics(query_key,keyword,origin,enabled) VALUES ('legacy','legacy','seed',true),('ubuntu','Ubuntu','seed',false),('debian','Debian','manual',true)`)
	if err != nil {
		t.Fatal(err)
	}
	rt.seedHarvestTopics(ctx)
	rt.seedHarvestTopics(ctx)
	got, e := rt.pickHarvestTopics(ctx, 150, []string{"Debian"})
	if e != nil || len(got) != len(topics)-1 || got[0] != "Debian" {
		t.Fatalf("%v %d %v", e, len(got), got)
	}
	for _, kw := range got {
		if kw == "legacy" || kw == "Ubuntu" {
			t.Fatal(kw)
		}
	}
}

func TestExplicitTopicLanguageKeepsOtherHarvestTopics(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	rt := New(db, &config.Config{})
	if _, err := db.Exec(ctx, `INSERT INTO sources(id,name,kind,config) VALUES('netsearch','test','netsearch','{"topic_language":"ja"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO harvest_topics(query_key,keyword,origin,lang,pack_version) VALUES
 ('algebra','algebra','seed','en',$1), ('数学','数学','seed','zh',$1), ('代数学','代数学','seed','ja',$1), ('算法','算法','seed','zh',$1)`, packVersion); err != nil {
		t.Fatal(err)
	}
	got, err := rt.pickHarvestTopics(ctx, 3, nil)
	if err != nil || len(got) != 3 || got[0] != "代数学" || (got[1] != "algebra" && got[2] != "algebra") {
		t.Fatalf("unexpected language rotation %v %v", got, err)
	}
}

func TestRecentSearchChecksShareBatch(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.Exec(ctx, `INSERT INTO resources(title,name_key) VALUES ('test','test');
 INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_due_at)
 SELECT (SELECT id FROM resources LIMIT 1),'direct',i::text,'https://h'||i||'.example/a.zip','',now()-interval '1 hour'*i FROM generate_series(1,40)i;
 INSERT INTO search_tasks(id,keyword,query_key) VALUES(gen_random_uuid(),'query','key');
 INSERT INTO search_evidence(task_id,engine,link_id,version,generation)
 SELECT (select id from search_tasks limit 1),'fixture',id,1,1 FROM resource_links WHERE identity in ('1','2','3','4')`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, dueChecksSQL, []string{"direct"}, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n, recent := 0, 0
	for rows.Next() {
		var d dueLink
		if err = rows.Scan(&d.id, &d.provider, &d.url, &d.raw, &d.code); err != nil {
			t.Fatal(err)
		}
		n++
		if d.id <= 4 {
			recent++
		}
	}
	if n != 4 || recent != 2 || rows.Err() != nil {
		t.Fatal(n, recent, rows.Err())
	}
}

func TestOperatorCheckShare(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.Exec(ctx, `WITH r AS (INSERT INTO resources(title) VALUES('Fixture') RETURNING id),
 newlinks AS (INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_due_at)
 SELECT r.id,'direct',i::text,'https://h'||i||'.example/a.zip','',now()-interval '1 hour'*i
 FROM r CROSS JOIN generate_series(1,40)i RETURNING id,identity)
 INSERT INTO link_occurrences(link_id,source_id,page_url,raw_uri)
 SELECT id,'web:test.example','https://test.example/','test' FROM newlinks WHERE identity::int<=20`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, dueChecksSQL, []string{"direct"}, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n, recent := 0, 0
	for rows.Next() {
		var d dueLink
		if err := rows.Scan(&d.id, &d.provider, &d.url, &d.raw, &d.code); err != nil {
			t.Fatal(err)
		}
		n++
		if d.id <= 20 {
			recent++
		}
	}
	if n != 8 || recent != 6 || rows.Err() != nil {
		t.Fatal(n, recent, rows.Err())
	}
}

func TestFirstChecksSkipLeasedAndOlderLinks(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.Exec(ctx, `WITH r AS (INSERT INTO resources(title) VALUES('Fixture') RETURNING id),
 links AS (INSERT INTO resource_links(resource_id,provider,identity,canonical_url,raw_uri,check_due_at)
 SELECT r.id,'direct',i::text,'https://h'||i||'.example/a.zip','',now()+ CASE WHEN i=1 THEN interval '1 hour' ELSE interval '-1 hour' END
 FROM r CROSS JOIN generate_series(1,4)i RETURNING id,identity)
 INSERT INTO link_occurrences(link_id,source_id,page_url,raw_uri,first_seen_at)
 SELECT id,CASE WHEN identity='2' THEN 'webcrawl' ELSE 'web:test.example' END,'https://test.example/','test',now()-CASE WHEN identity='3' THEN interval '1 day' ELSE interval '1 minute' END FROM links`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var d dueLink
	if err := tx.QueryRow(ctx, firstChecksSQL, []string{"direct"}, 8).Scan(&d.id, &d.provider, &d.url, &d.raw, &d.code); err != nil || d.url != "https://h4.example/a.zip" {
		t.Fatal(err, d.url)
	}
	rows, err := db.Query(ctx, firstChecksSQL, []string{"direct"}, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatal("double claim", rows.Err())
	}
}
