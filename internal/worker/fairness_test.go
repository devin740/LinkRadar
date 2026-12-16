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
