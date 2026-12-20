package pgmanager

import (
	"context"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/bootstrap"
	"github.com/google/uuid"
	"os"
	"testing"
	"time"
)

func TestRestart(t *testing.T) {
	bin := os.Getenv("LR_TEST_PG_BIN")
	if bin == "" {
		t.Skip("specify LR_TEST_PG_BIN")
	}
	p, e := platform.Instance(t.TempDir()+"/中文 路径", uuid.NewString())
	if e != nil {
		t.Fatal(e)
	}
	l, e := p.Listen()
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	secret := uuid.NewString()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		start := time.Now()
		c, e := Open(ctx, p, bin, secret)
		if e != nil {
			for _, name := range []string{"setup", "postgres"} {
				b, _ := os.ReadFile(p.Dir + "/logs/" + name + ".log")
				t.Log(string(b))
			}
			t.Fatal(e)
		}
		func() {
			defer func() {
				if e := c.Close(); e != nil {
					t.Error(e)
				}
			}()
			if e := bootstrap.Initialize(ctx, c.Pool); e != nil {
				t.Fatal(e)
			}
			if i == 0 {
				if _, e = c.Pool.Exec(ctx, "CREATE TABLE sample(id int); INSERT INTO sample VALUES(111)"); e != nil {
					t.Fatal(e)
				}
			}
			var n int
			if e = c.Pool.QueryRow(ctx, "select id from sample").Scan(&n); e != nil || n != 111 {
				t.Fatal(e, n)
			}
			t.Log("startup", i, time.Since(start), "record", n)
			if i == 1 {
				testRestore(t, c, secret)
			}
		}()
	}
}
