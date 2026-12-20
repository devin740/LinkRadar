package pgmanager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Rehearse accepts only a locally produced dump with a matching job receipt.
// Never route user-selected SQL or a caller-supplied path into pg_restore.
func (c *Cluster) Rehearse(ctx context.Context, owner, instance, filename string) (out wire.Page, err error) {
	if filepath.Base(filename) != filename || !strings.HasSuffix(filename, "-manual.dump") {
		return out, pgx.ErrNoRows
	}
	var digest string
	if err = c.Pool.QueryRow(ctx, `SELECT result->>'sha256' FROM jobs WHERE kind='backup' AND state='succeeded' AND result->>'file'=$1 AND result ? 'sha256' ORDER BY id DESC LIMIT 1`, filename).Scan(&digest); err != nil {
		return
	}
	f, e := os.OpenInRoot(backup.Dir(), filename)
	if e != nil {
		return out, e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, f)
	if e != nil || digest != hex.EncodeToString(h.Sum(nil)) {
		return out, errors.New("备份摘要不匹配")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return
	}
	free, e := platform.Free(c.dir)
	if e != nil || free < uint64(n)*4+(512<<20) {
		return out, errors.New("恢复演练空间不足")
	}
	cfg, e := c.config("lr_owner", owner, "postgres")
	if e != nil {
		return out, e
	}
	admin, e := pgx.ConnectConfig(ctx, cfg)
	if e != nil {
		return out, e
	}
	defer admin.Close(context.Background())
	var locked bool
	if e = admin.QueryRow(ctx, "select pg_try_advisory_lock(1487902)").Scan(&locked); e != nil || !locked {
		return out, errors.New("恢复演练正在运行")
	}
	name := "lr_check_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name+" OWNER lr_app"); err != nil {
		return
	}
	// This database was created above in this call, under a fresh identifier.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, e := admin.Exec(cleanup, "DROP DATABASE "+name+" WITH (FORCE)"); e != nil && err == nil {
			err = e
		}
	}()
	tool := "pg_restore"
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(c.bin, tool), "--exit-on-error", "--no-owner", "--no-acl", "-h", c.host, "-p", strconv.Itoa(c.port), "-U", "lr_app", "-d", name)
	cmd.Stdin = f
	cmd.Env = append(os.Environ(), "PGPASSWORD="+c.password)
	platform.Hide(cmd)
	if e = cmd.Run(); e != nil {
		return out, e
	}
	restoredConfig, e := c.config("lr_app", c.password, name)
	if e != nil {
		return out, e
	}
	restored, e := pgx.ConnectConfig(ctx, restoredConfig)
	if e != nil {
		return out, e
	}
	defer restored.Close(context.Background())
	var ok bool
	if e = restored.QueryRow(ctx, `SELECT EXISTS(SELECT FROM client_instance i JOIN client_devices d ON d.id=i.id AND d.is_local WHERE i.id=$1) AND NOT EXISTS(SELECT FROM pg_roles WHERE rolname=current_user AND rolsuper) AND NOT EXISTS(SELECT FROM admin_users)`, instance).Scan(&ok); e != nil || !ok {
		return out, errors.New("恢复库身份不符")
	}
	for _, table := range []string{"resources", "resource_links", "sources", "classifications", "suppressions", "saved_searches", "saved_matches"} {
		v := wire.Item{ID: table}
		if e = restored.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&v.Count); e != nil {
			return out, e
		}
		out.Items = append(out.Items, v)
	}
	out.Status = "verified"
	return
}
