// Package pgmanager starts a private PostgreSQL 16 cluster under the user's account.
package pgmanager

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Cluster struct {
	Pool     *pgxpool.Pool
	bin, dir string
	host     string
	port     int
	password string
}

func (c *Cluster) tool(ctx context.Context, name string, args ...string) error {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(c.bin, name), args...)
	cmd.Dir = c.dir
	platform.Hide(cmd)
	log, e := os.OpenFile(filepath.Join(c.dir, "logs", "setup.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer log.Close()
	cmd.Stdout = log
	cmd.Stderr = log
	if e = cmd.Run(); e != nil {
		return fmt.Errorf("%s 执行失败，请检查 logs/setup.log: %w", name, e)
	}
	return nil
}
func (c *Cluster) init(ctx context.Context, secret string) error {
	v, e := os.ReadFile(filepath.Join(c.dir, "data", "PG_VERSION"))
	if e == nil {
		if strings.TrimSpace(string(v)) != "16" {
			return errors.New("数据库版本不兼容")
		}
		return nil
	}
	if _, err := os.Lstat(filepath.Join(c.dir, "data")); !os.IsNotExist(err) {
		return errors.New("现有库无法识别，已保留原目录")
	}
	tmp, e := os.MkdirTemp(c.dir, "init-")
	if e != nil {
		return e
	}
	// The file contains the random bootstrap credential, never a user's password.
	f, e := os.CreateTemp(filepath.Join(c.dir, "run"), "init-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.WriteString(secret + "\n")
	f.Close()
	if e != nil {
		return e
	}
	args := []string{"-D", filepath.Base(tmp), "-E", "UTF8", "--locale=C", "--data-checksums", "-A", "scram-sha-256", "-U", "lr_owner", "--pwfile=" + filepath.Join("run", filepath.Base(f.Name()))}
	inputs, release, e := initInputs(c.bin)
	if e != nil {
		return e
	}
	defer release()
	if inputs != "" {
		args = append(args, "-L", inputs)
	}
	if e = c.tool(ctx, "initdb", args...); e != nil {
		return e
	}
	return os.Rename(tmp, filepath.Join(c.dir, "data"))
}
func (c *Cluster) config(user, pass, db string) (*pgx.ConnConfig, error) {
	cfg, e := pgx.ParseConfig("sslmode=disable")
	if e != nil {
		return nil, e
	}
	cfg.Host = c.host
	cfg.Port = uint16(c.port)
	cfg.Database = db
	cfg.User = user
	cfg.Password = pass
	cfg.Fallbacks = nil
	cfg.ConnectTimeout = 4 * time.Second
	return cfg, nil
}

// Open requires the instance lock and a secret from the system keyring.
func Open(ctx context.Context, p platform.Paths, bin, secret string) (*Cluster, error) {
	if len(secret) < 32 || !filepath.IsAbs(bin) {
		return nil, errors.New("无效的运行时或凭据")
	}
	if free, e := platform.Free(p.Dir); e != nil || free < 512<<20 {
		return nil, errors.New("需要至少 512 MiB 可用空间")
	}
	c := &Cluster{bin: bin, dir: p.Dir, password: fmt.Sprintf("%x", sha256.Sum256([]byte("app:"+secret)))}
	if e := c.init(ctx, secret); e != nil {
		return nil, e
	}
	if _, e := os.Lstat(filepath.Join(p.Dir, "data", "postmaster.pid")); !os.IsNotExist(e) {
		return nil, errors.New("数据库可能仍在运行，请检查该实例的日志")
	}
	opts, e := c.endpoint(p)
	if e != nil {
		return nil, e
	}
	opts += " -c cluster_name=" + p.ID
	if e = c.tool(ctx, "pg_ctl", "-D", "data", "-l", "logs/postgres.log", "-o", opts, "-w", "-t", "30", "start"); e != nil {
		return nil, e
	}
	// pg_ctl started the specific fresh data directory. Never stop an existing PID on failure.
	ready := false
	defer func() {
		if !ready {
			c.Close()
		}
	}()
	if e = c.tool(ctx, "pg_isready", "-h", c.host, "-p", fmt.Sprint(c.port), "-U", "lr_owner", "-d", "postgres"); e != nil {
		return nil, e
	}
	cfg, e := c.config("lr_owner", secret, "postgres")
	if e != nil {
		return nil, e
	}
	admin, e := pgx.ConnectConfig(ctx, cfg)
	if e != nil {
		return nil, errors.New("本机数据库认证失败，请检查系统凭据")
	}
	defer admin.Close(context.Background())
	var role, db, valid bool
	if e = admin.QueryRow(ctx, `SELECT current_setting('cluster_name')=$1 AND current_setting('server_version_num')::int/10000=16 AND current_user='lr_owner',EXISTS(SELECT FROM pg_roles WHERE rolname='lr_app'),EXISTS(SELECT FROM pg_database WHERE datname='linkradar')`, p.ID).Scan(&valid, &role, &db); e != nil || !valid {
		return nil, errors.New("数据库身份验证失败")
	}
	if !role {
		if _, e = admin.Exec(ctx, "CREATE ROLE lr_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '"+c.password+"'"); e != nil {
			return nil, e
		}
	}
	if !db {
		if _, e = admin.Exec(ctx, "CREATE DATABASE linkradar OWNER lr_app"); e != nil {
			return nil, e
		}
	}
	pc, e := pgxpool.ParseConfig("sslmode=disable")
	if e != nil {
		return nil, e
	}
	pc.ConnConfig, e = c.config("lr_app", c.password, "linkradar")
	if e != nil {
		return nil, e
	}
	pc.MaxConns = 16
	c.Pool, e = pgxpool.NewWithConfig(ctx, pc)
	if e != nil {
		return nil, e
	}
	if e = c.Pool.QueryRow(ctx, `SELECT current_database()='linkradar' AND current_user='lr_app' AND NOT rolsuper AND current_setting('cluster_name')=$1 FROM pg_roles WHERE rolname=current_user`, p.ID).Scan(&valid); e != nil || !valid {
		return nil, errors.New("业务库校验失败")
	}
	ready = true
	return c, nil
}
func (c *Cluster) Close() error {
	if c.Pool != nil {
		c.Pool.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	return c.tool(ctx, "pg_ctl", "-D", "data", "-m", "fast", "-w", "-t", "30", "stop")
}
func (c *Cluster) endpoint(p platform.Paths) (string, error) {
	if runtime.GOOS != "windows" {
		c.host = p.SocketDir()
		c.port = 5432
		return "-h '' -k " + c.host + " -p 5432", nil
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return "", e
	}
	c.host = "127.0.0.1"
	c.port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	return fmt.Sprintf("-h 127.0.0.1 -p %d", c.port), nil
}

func (c *Cluster) DatabaseURL() string {
	return fmt.Sprintf("postgres://lr_app:%s@localhost:%d/linkradar?sslmode=disable&host=%s", c.password, c.port, url.QueryEscape(c.host))
}
