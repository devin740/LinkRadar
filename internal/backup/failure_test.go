package backup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/devin740/LinkRadar/internal/testdb"
)

// A path occupied by a regular file must fail before pg_dump is launched.
// The previous dump and the cross-process lock must survive the failure.
func TestBackupPreflightFailure(t *testing.T) {
	if !Available() {
		t.Skip("requires pg_dump executable")
	}
	pool := testdb.New(t)
	ctx := t.Context()
	prior := filepath.Join(t.TempDir(), "prior.dump")
	if err := os.WriteFile(prior, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LR_BACKUP_DIR", filepath.Join(prior, "unwritable"))
	if _, err := Run(ctx, pool, "", "manual"); err == nil {
		t.Fatal("write succeeded on non-directory")
	}
	if b, err := os.ReadFile(prior); err != nil || string(b) != "old" {
		t.Fatal("previous backup damaged", err)
	}
	var held bool
	if err := pool.QueryRow(ctx, "select exists(select from pg_locks where locktype='advisory' and database=(select oid from pg_database where datname=current_database()) and objid=$1)", lockID).Scan(&held); err != nil || held {
		t.Fatal("leaked lock", err)
	}
}
