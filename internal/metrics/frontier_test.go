package metrics

import (
	"github.com/devin740/LinkRadar/internal/testdb"
	"testing"
)

func TestActiveQueueAndDHTRates(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	_, err := pool.Exec(ctx, `INSERT INTO sources(id,kind,name,enabled,config)
 VALUES('webcrawl','webcrawl','test',true,'{"seeds":["https://docs.example.org/downloads/"]}')
 ON CONFLICT(id) DO UPDATE SET enabled=true,config=excluded.config;
 INSERT INTO crawl_frontier(url,host) VALUES('https://docs.example.org/child','example.org'),('https://removed.example.org/','example.org');
 INSERT INTO crawl_runs(source_id,mode,status,finished_at,stats) VALUES
 ('native-dht','incremental','completed',now(), '{"dht":{"Hashes":33,"Verified":4},"new_links":3}'),
 ('native-dht','incremental','completed',now()-interval '2 hours','{"dht":{"Hashes":44,"Verified":5},"new_links":4}')`)
	if err != nil {
		t.Fatal(err)
	}
	f, err := frontier(ctx, pool)
	if err != nil || f.queued != 1 {
		t.Fatalf("active queue %+v, %v", f, err)
	}
	d := New(pool).Detail(ctx)
	if d.DHTLinks24h != 7 || d.DHTHashes1h != 33 || d.DHTVerified1h != 4 || d.DHTNew1h != 3 {
		t.Errorf("DHT %d %d %d %d", d.DHTLinks24h, d.DHTHashes1h, d.DHTVerified1h, d.DHTNew1h)
	}
}
