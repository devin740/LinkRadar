package pgmanager

import (
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

func testRestore(t *testing.T, c *Cluster, secret string) {
	t.Helper()
	bin := func(name string) string {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		return filepath.Join(c.bin, name)
	}
	t.Setenv("LR_PG_DUMP", bin("pg_dump"))
	t.Setenv("LR_BACKUP_DIR", filepath.Join(c.dir, "backups"))
	ctx := t.Context()
	info, e := backup.Run(ctx, c.Pool, c.DatabaseURL(), "manual")
	if e != nil {
		t.Fatal(e)
	}
	cfg, _ := c.config("lr_owner", secret, "postgres")
	admin, e := pgx.ConnectConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close(ctx)
	db := "restore_" + uuid.NewString()[:8]
	if _, e = admin.Exec(ctx, "CREATE DATABASE "+db+" OWNER lr_app"); e != nil {
		t.Fatal(e)
	}
	command := exec.CommandContext(ctx, bin("pg_restore"), "--exit-on-error", "--no-owner", "-h", c.host, "-p", strconv.Itoa(c.port), "-U", "lr_app", "-d", db, filepath.Join(backup.Dir(), info.Name))
	platform.Hide(command)
	command.Env = append(os.Environ(), "PGPASSWORD="+c.password)
	if msg, e := command.CombinedOutput(); e != nil {
		t.Fatalf("%s %v", msg, e)
	}
	cfg, _ = c.config("lr_app", c.password, db)
	restored, e := pgx.ConnectConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close(ctx)
	var valid bool
	if e = restored.QueryRow(ctx, "select (select id from sample)=111 and exists(select from sources) and not exists(select from admin_users)").Scan(&valid); e != nil || !valid {
		t.Fatal(e)
	}
	t.Log("restored", info.Size, "bytes into separate database")
}
