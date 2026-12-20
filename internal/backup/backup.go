// Package backup makes portable database dumps (pg_dump custom format) that scripts/restore.sh
// or `pg_restore` can load on any PostgreSQL 16+ server.
package backup

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Info describes one backup file.
type Info struct {
	Name string
	Size int64
	At   time.Time
}

var nameRe = regexp.MustCompile(`^linkradar-\d{8}T\d{6}Z(-[a-z]+)?\.dump$`)

// Dir is where backups are kept (LR_BACKUP_DIR, default /app/backups, else ./backups).
func Dir() string {
	if d := os.Getenv("LR_BACKUP_DIR"); d != "" {
		return d
	}
	if st, err := os.Stat("/app/backups"); err == nil && st.IsDir() {
		return "/app/backups"
	}
	return "backups"
}

// pgDump finds a pg_dump of version 16 or newer (bundled in the image, else PATH).
func pgDump() (bin string, env []string, err error) {
	if p := os.Getenv("LR_PG_DUMP"); filepath.IsAbs(p) {
		if _, e := os.Stat(p); e != nil {
			return "", nil, e
		}
		return p, os.Environ(), nil
	}
	if _, err := os.Stat("/usr/local/pgtools/pg_dump"); err == nil {
		return "/usr/local/pgtools/pg_dump", append(os.Environ(), "LD_LIBRARY_PATH=/usr/local/pgtools/lib"), nil
	}
	if p, err := exec.LookPath("pg_dump"); err == nil {
		return p, os.Environ(), nil
	}
	return "", nil, errors.New("找不到 pg_dump（镜像内置于 /usr/local/pgtools；本地运行请安装 PostgreSQL 16 客户端）")
}

// Available reports whether backups can be made from this process.
func Available() bool { _, _, err := pgDump(); return err == nil }

// lockID serializes backups across the web and worker processes.
const lockID = 7710042

// Run writes a new dump. tag is "manual" or "auto".
func Run(ctx context.Context, pool *pgxpool.Pool, databaseURL, tag string) (Info, error) {
	bin, env, err := pgDump()
	if err != nil {
		return Info{}, err
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return Info{}, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, lockID).Scan(&got); err != nil {
		return Info{}, err
	}
	if !got {
		return Info{}, errors.New("另一个备份正在进行")
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, lockID)
	dir := Dir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Info{}, err
	}
	name := "linkradar-" + time.Now().UTC().Format("20060102T150405Z") + "-" + tag + ".dump"
	final := filepath.Join(dir, name)
	tmp := final + ".tmp"
	cctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	if databaseURL == "" {
		return Info{}, errors.New("database not configured")
	}
	if u, e := url.Parse(databaseURL); e == nil && u.User != nil {
		if pass, ok := u.User.Password(); ok {
			env = append(env, "PGPASSWORD="+pass)
			u.User = url.User(u.User.Username())
			databaseURL = u.String()
		}
	}
	cmd := exec.CommandContext(cctx, bin, "--format=custom", "--no-owner", "--no-privileges", "--exclude-table-data=public.sessions", "--compress=6", "--file="+tmp, "--dbname="+databaseURL)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(tmp)
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return Info{}, fmt.Errorf("pg_dump 失败：%v %s", err, msg)
	}
	if err := os.Rename(tmp, final); err != nil {
		return Info{}, err
	}
	st, err := os.Stat(final)
	if err != nil {
		return Info{}, err
	}
	return Info{Name: name, Size: st.Size(), At: st.ModTime()}, nil
}

// List returns backups, newest first.
func List() []Info {
	ents, _ := os.ReadDir(Dir())
	var out []Info
	for _, e := range ents {
		if e.IsDir() || !nameRe.MatchString(e.Name()) {
			continue
		}
		if st, err := e.Info(); err == nil {
			out = append(out, Info{Name: e.Name(), Size: st.Size(), At: st.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// Path returns the file of a backup, refusing anything that is not a backup name.
func Path(name string) (string, bool) {
	if !nameRe.MatchString(name) {
		return "", false
	}
	p := filepath.Join(Dir(), name)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// Delete removes one backup.
func Delete(name string) error {
	p, ok := Path(name)
	if !ok {
		return errors.New("没有这个备份")
	}
	return os.Remove(p)
}

// Prune keeps the newest keep automatic backups (manual ones are kept until deleted).
func Prune(keep int) {
	n := 0
	for _, b := range List() {
		if !strings.HasSuffix(b.Name, "-auto.dump") {
			continue
		}
		n++
		if n > keep {
			_ = os.Remove(filepath.Join(Dir(), b.Name))
		}
	}
}

// Latest is the newest backup time (zero if none).
func Latest() time.Time {
	if l := List(); len(l) > 0 {
		return l[0].At
	}
	return time.Time{}
}

// Disk returns free bytes on the backup volume (0 if unknown).
func DiskFree() uint64 { return diskFree(Dir()) }
