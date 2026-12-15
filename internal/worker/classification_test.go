package worker

import (
	"context"
	"testing"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/testdb"
)

func TestRepairLegacyNameKeysAndPreserveCategoryLocks(t *testing.T) {
	ctx := context.Background()
	rt := New(testdb.New(t), &config.Config{})
	_, err := rt.Pool.Exec(ctx, `INSERT INTO resources(title,name_key,category,manual_locks) VALUES
 ('There Will Be Blood (2007).avi','there','uncategorized','{}'),
 ('There you all are！你们都在啊.m4a','there','uncategorized','{}'),
 ('There you go.mp3','there','course','{category}')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.handleReclassify(ctx, &jobs.Job{}); err != nil {
		t.Fatal(err)
	}
	var keys int
	var cats []string
	if err := rt.Pool.QueryRow(ctx, `select count(distinct name_key),array_agg(category order by id) from resources`).Scan(&keys, &cats); err != nil || keys != 3 || len(cats) != 3 || cats[0] != "movie" || cats[1] != "music" || cats[2] != "course" {
		t.Fatalf("keys=%d categories=%v err=%v", keys, cats, err)
	}
}

func TestStagingAndNativeDiscoveryPriority(t *testing.T) {
	t.Setenv("LR_NATIVE_DHT", "true")
	ctx := context.Background()
	rt := New(testdb.New(t), &config.Config{})
	if _, err := rt.Pool.Exec(ctx, `insert into sources(id,kind,name,enabled,interval_seconds,next_run_at) values
 ('sample-dht','native_dht','sample-dht',true,60,now()),
 ('sample-web','webcrawl','sample-web',true,60,now());
insert into staged_items(source_id,item_key,payload) values ('sample-dht','example','{}')`); err != nil {
		t.Fatal(err)
	}
	if err := rt.scheduleTick(ctx); err != nil {
		t.Fatal(err)
	}
	var lane string
	if err := rt.Pool.QueryRow(ctx, `select lane from jobs where dedupe_key='discover:sample-dht:incremental'`).Scan(&lane); err != nil || lane != "native_dht" {
		t.Fatalf("lane %s %v", lane, err)
	}
	var keys []string
	err := rt.Pool.QueryRow(ctx, `select array_agg(dedupe_key order by priority desc) from jobs
 where dedupe_key in ('ingest_staged','discover:sample-dht:incremental','discover:sample-web:incremental')`).Scan(&keys)
	if err != nil || len(keys) != 3 || keys[0] != "ingest_staged" || keys[1] != "discover:sample-dht:incremental" {
		t.Fatalf("%v %v", keys, err)
	}
}
