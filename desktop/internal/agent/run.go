package agent

import (
	"context"
	"errors"
	"github.com/devin740/LinkRadar/desktop/internal/pgmanager"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"github.com/devin740/LinkRadar/internal/backup"
	"github.com/devin740/LinkRadar/internal/bootstrap"
	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/sysstat"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

func initialize(ctx context.Context, pool *pgxpool.Pool, id string, collect bool) error {
	if e := bootstrap.Initialize(ctx, pool); e != nil {
		return e
	}
	if err := seedRegistry(ctx, pool); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "INSERT INTO client_devices(id,name,is_local) VALUES($1,'Desktop',true) ON CONFLICT(id) DO NOTHING", id)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 1 {
			if _, e = tx.Exec(ctx, "UPDATE client_instance SET id=$1", id); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO settings(key,value) VALUES('app',jsonb_build_object('collection_paused',$1::boolean,'reuse_searches',false,'ai_enabled',false,'link_check_enabled',true)) ON CONFLICT DO NOTHING`, !collect); e != nil {
				return e
			}
		}
		var valid bool
		if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM client_instance i JOIN client_devices d ON i.id=d.id WHERE d.is_local AND i.id=$1)", id).Scan(&valid); e != nil {
			return e
		}
		if !valid {
			return errors.New("实例身份不一致")
		}
		return nil
	})
}

var configureTest func(context.Context, *worker.Runtime) error

func Run(ctx context.Context, root, bin string, start platform.Launch) error {
	if start.Generation == "" || len(start.Secret) < 32 {
		return errors.New("无效的启动请求")
	}
	p, e := platform.Instance(root, start.ID)
	if e != nil {
		return e
	}
	lock, e := p.Lock()
	if e != nil {
		return e
	}
	defer lock.Unlock()
	listen, e := p.Listen()
	if e != nil {
		return e
	}
	defer listen.Close()
	for _, pair := range os.Environ() {
		k, _, _ := strings.Cut(pair, "=")
		upper := strings.ToUpper(k)
		if strings.HasPrefix(upper, "LR_") || strings.HasPrefix(upper, "PG") || strings.HasSuffix(upper, "_PROXY") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "API_KEY") || upper == "DATABASE_URL" {
			os.Unsetenv(k)
		}
	}
	// Migration 0058 requires fresh consent. Reading the old dht.opt-in here
	// would undo the migration before the first worker even starts.
	access := &localAccess{marker: filepath.Join(p.Dir, "dht-0058.opt-in")}
	access.dnsMarker = filepath.Join(p.Dir, "dns.opt-in")
	access.dns.enabled.Store(markerEnabled(access.dnsMarker))
	access.configFile = filepath.Join(p.Dir, "integrations.json")
	access.config = readServices(access.configFile)
	if err := access.config.apply(); err != nil {
		return err
	}
	access.dht = access.enabled()
	if err := os.Setenv("LR_NATIVE_DHT", strconv.FormatBool(access.dht)); err != nil {
		return err
	}
	dump := "pg_dump"
	if runtime.GOOS == "windows" {
		dump += ".exe"
	}
	os.Setenv("LR_PG_DUMP", filepath.Join(bin, dump))
	os.Setenv("LR_STORAGE_PATH", p.Dir)
	// Prime the CPU baseline while the database starts, before the first dashboard query.
	sysstat.Read()
	os.Setenv("LR_BACKUP_DIR", filepath.Join(p.Dir, "backups"))
	cluster, e := pgmanager.Open(ctx, p, bin, start.DatabaseKey)
	if e != nil {
		return e
	}
	defer cluster.Close()
	if e = initialize(ctx, cluster.Pool, p.ID, start.Collect); e != nil {
		return errors.New("本机库迁移或初始化失败，已保留原始数据")
	}
	if _, e = cluster.Pool.Exec(ctx, "UPDATE sources SET enabled=$1 WHERE id='native-dht' AND enabled<>$1", access.dht); e != nil {
		return e
	}
	cfg := defaults()
	cfg.DatabaseURL = cluster.DatabaseURL()
	cfg.BrowserURL = access.config.Browser
	cfg.BrowserSlots = 2
	rt := worker.New(cluster.Pool, cfg)
	rt.Desktop = true
	rt.Fetch.SyntheticDNS = access.dns.resolve
	if configureTest != nil {
		if e = configureTest(ctx, rt); e != nil {
			return e
		}
	}
	handler := &clientapi.API{WakeScheduler: rt.WakeScheduler, Pool: cluster.Pool, Settings: rt.Settings, LocalID: p.ID, Secret: start.Secret, Generation: start.Generation}
	// Lazily initialize shared controllers. No HTTP listener, admin account,
	// session cookie or external WebView is created for the workbench.
	controllers := sync.OnceValues(func() (*web.Server, error) {
		s, err := web.New(cluster.Pool, cfg)
		if err != nil {
			return nil, err
		}
		s.Settings = rt.Settings
		s.Pipeline = rt.Pipeline
		return s, nil
	})
	access.controllers = controllers
	defer access.close()
	handler.LocalAccess = access.control
	tools := sync.OnceValues(func() (clientapi.Workbench, error) {
		s, err := controllers()
		if err != nil {
			return nil, err
		}
		return s.Workbench(true), nil
	})
	handler.Workbench = func(ctx context.Context, c wire.Command, apply, full bool, device, host string) (wire.Page, int) {
		run, err := tools()
		if err != nil {
			return wire.Page{Message: "工作台初始化失败"}, 503
		}
		return run(ctx, c, apply, full, device, host)
	}
	handler.LocalStorage = func(ctx context.Context, name string) (out wire.Page, err error) {
		if name != "" {
			return cluster.Rehearse(ctx, start.DatabaseKey, p.ID, name)
		}
		free, e := platform.Free(p.Dir)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, wire.Item{ID: "disk", Title: p.Dir, Size: strconv.FormatUint(free, 10)})
		for _, b := range backup.List() {
			if len(out.Items) >= 26 {
				break
			}
			v := wire.Item{Title: b.Name, Size: strconv.FormatInt(b.Size, 10), Date: b.At.UTC().Format(time.RFC3339)}
			e = cluster.Pool.QueryRow(ctx, `SELECT coalesce((SELECT result->>'sha256' FROM jobs WHERE kind='backup' AND state='succeeded' AND result->>'file'=$1 ORDER BY id DESC LIMIT 1),'')`, b.Name).Scan(&v.Detail)
			if e != nil {
				return out, e
			}
			v.Enabled = strings.HasSuffix(b.Name, "-manual.dump") && len(v.Detail) == 64
			out.Items = append(out.Items, v)
		}
		return
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 10 * time.Minute}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- rt.Run(run); cancel() }()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-run.Done()
		stop, release := context.WithTimeout(context.Background(), 10*time.Second)
		defer release()
		if server.Shutdown(stop) != nil {
			server.Close()
		}
	}()
	e = server.Serve(listen)
	cancel()
	<-drained
	if err := <-done; err != nil {
		return err
	}
	if !errors.Is(e, http.ErrServerClosed) {
		return e
	}
	return nil
}
