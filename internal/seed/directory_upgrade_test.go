package seed

import (
	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/testdb"
	"testing"
)

func TestDirectoryUpgrade(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	// Recreate the exact 0063 shape in an isolated, disposable database.
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE version='0064_independent_engines';
 DROP INDEX directory_first_due,directory_parent,link_created_window;
 ALTER TABLE directory_frontier DROP COLUMN depth,DROP COLUMN checked_at,DROP COLUMN reason,DROP COLUMN quality,DROP COLUMN fingerprint,DROP COLUMN region;
 INSERT INTO sources(id,kind,name,enabled,config) VALUES ('webcrawl','webcrawl','old',true,'{"directory_enabled":false,"directory_seeds":["https://example.org/"],"seeds":["https://example.net/"]}'),('off','rss','off',false,'{}');
 INSERT INTO sites(host,url,status,manual_locks) VALUES ('example.org','https://example.org/','hidden','{status,category}')`); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Migrate(ctx, pool); err != nil || len(n) != 1 {
		t.Fatal(n, err)
	}
	if _, err := Sources(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT NOT enabled AND config->'directory_seeds'->>0='https://example.org/' AND NOT config?'seeds' FROM sources WHERE id='directory')
 AND (SELECT config->'seeds'->>0='https://example.net/' FROM sources WHERE id='webcrawl')
 AND (SELECT NOT enabled FROM sources WHERE id='off')
 AND (SELECT status='hidden' AND cardinality(manual_locks)=2 FROM sites WHERE host='example.org')`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
