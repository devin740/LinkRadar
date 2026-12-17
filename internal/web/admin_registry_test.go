package web

import (
	"github.com/devin740/LinkRadar/internal/registry"
	"github.com/devin740/LinkRadar/internal/testdb"
	"github.com/jackc/pgx/v5"
	"strings"
	"testing"
)

func TestRegistryLifecycle(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	input := `{"schema":"LinkRadar.source-catalog/1.0","records":[{"id":"guten","homepage":"https://example.com/","name":"Books","group":"core","mode":"F"}]}`
	if _, e := pool.Exec(ctx, `insert into sources(id,kind,name,enabled)values('meta-gutenberg','metadata','books',false)`); e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"dry", "apply", "apply"} {
		c, e := registry.Import(ctx, pool, strings.NewReader(input), mode == "apply")
		if e != nil || c.Total != 1 || (mode == "dry" && c.Batch != 0) {
			t.Fatal(c, e)
		}
	}
	for _, cmd := range [][]string{{"lock", "guten"}, {"unlock", "guten"}} {
		if err := registry.Run(ctx, pool, cmd, nil, nil); err != nil {
			t.Fatal(err)
		}
		c, e := registry.Import(ctx, pool, strings.NewReader(strings.Replace(input, "Books", "Book data", 1)), true)
		if e != nil || cmd[0] == "lock" && c.Locked != 1 || cmd[0] == "unlock" && c.Updated != 1 {
			t.Fatal(c, e)
		}
	}
	if err := registry.Run(ctx, pool, []string{"withdraw", "2"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	rows, e := pool.Query(ctx, registryRows, "", "", "", "", "core", "disabled", "", 0)
	if e != nil {
		t.Fatal(e)
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[registryItem])
	if e != nil || len(items) != 1 || items[0].Name != "Books" {
		t.Fatal(items, e)
	}
	rows, e = pool.Query(ctx, originMetrics, 24, "source")
	if e != nil {
		t.Fatal(e)
	}
	stats, e := pgx.CollectRows(rows, pgx.RowToStructByPos[originSummary])
	if e != nil || len(stats) < 1 {
		t.Fatal(stats, e)
	}
}
