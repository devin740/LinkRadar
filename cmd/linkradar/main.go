// Command linkradar is the single binary for LinkRadar.
//
//	linkradar web            serve the site, admin and internal API
//	linkradar worker         run scheduler + job workers (automatic collection)
//	linkradar migrate        apply migrations, seed built-in sources, ensure bootstrap admin
//	linkradar admin create   create an admin user (password generated if omitted)
//	linkradar admin reset    reset an admin password
//	linkradar check          verify configuration, database and upstream reachability
//	linkradar observe        print a runtime report (uptime, output, errors, recoveries)
//	linkradar demo-load      load offline fixtures as clearly-marked test data (LR_DEMO_MODE=true only)
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/linkcheck"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/observe"
	"github.com/devin740/LinkRadar/internal/registry"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/devin740/LinkRadar/internal/web"
	"github.com/devin740/LinkRadar/internal/worker"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel()})))
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cfg, err := config.Load()
	if err != nil {
		fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, args := os.Args[1], os.Args[2:]
	if cfg.DemoMode {
		switch cmd {
		case "web", "worker", "migrate", "demo-load", "version":
		default:
			fatal(errors.New("command unavailable in offline demo"))
		}
	}
	switch cmd {
	case "web":
		err = runWeb(ctx, cfg)
	case "worker":
		err = runWorker(ctx, cfg)
	case "registry":
		pool, e := connect(ctx, cfg)
		if e != nil {
			fatal(e)
		}
		err = registry.Run(ctx, pool, args, os.Stdin, os.Stdout)
		pool.Close()
	case "import-metadata":
		if len(args) < 1 || len(args) > 2 || len(args) == 2 && len(args[1]) != 64 {
			usage()
			os.Exit(2)
		}
		pool, e := connect(ctx, cfg)
		if e != nil {
			fatal(e)
		}
		var count int
		digest := ""
		if len(args) == 2 {
			digest = args[1]
		}
		count, err = worker.New(pool, cfg).ImportPartition(ctx, args[0], os.Stdin, digest)
		pool.Close()
		if err == nil {
			slog.Info("metadata imported", "changed", count)
		}
	case "repair-catalog":
		if len(args) != 1 {
			usage()
			os.Exit(2)
		}
		pool, e := connect(ctx, cfg)
		if e != nil {
			fatal(e)
		}
		var n int
		n, err = crawler.RepairCatalog(ctx, pool, args[0], os.Stdin)
		pool.Close()
		if err == nil {
			slog.Info("catalog titles repaired", "count", n)
		}
	case "migrate":
		err = runMigrate(ctx, cfg)
	case "admin":
		err = runAdmin(ctx, cfg, args)
	case "check":
		err = runCheck(ctx, cfg)
	case "observe":
		err = runObserve(ctx, cfg, args)
	case "demo-load":
		err = runDemo(ctx, cfg, args)
	case "search":
		err = runSearch(ctx, cfg, args)
	case "check-link":
		err = runCheckLink(ctx, cfg, args)
	case "version":
		fmt.Println(worker.Version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fatal(err)
	}
}

func logLevel() slog.Level {
	if os.Getenv("LR_DEBUG") == "1" {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: linkradar <web|worker|migrate|registry|import-metadata SOURCE [SHA256]|repair-catalog URL|admin|check|observe|demo-load|version>")
}

func fatal(err error) {
	slog.Error("fatal", "err", err)
	os.Exit(1)
}

func connect(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, error) {
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err = db.CheckMode(ctx, pool, cfg.DemoMode); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// waitMigrated blocks until migrations have been applied by `linkradar migrate`; web and worker
// never migrate on their own (single migration owner).
func waitMigrated(ctx context.Context, pool *pgxpool.Pool) error {
	for i := 0; ; i++ {
		pending, err := db.Pending(ctx, pool)
		if err == nil && len(pending) == 0 {
			return nil
		}
		if i == 0 || i%10 == 0 {
			slog.Warn("waiting for migrations (run `linkradar migrate`)", "pending", pending, "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

func runWeb(ctx context.Context, cfg *config.Config) error {
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := waitMigrated(ctx, pool); err != nil {
		return err
	}
	if err := db.CheckMode(ctx, pool, cfg.DemoMode); err != nil {
		return err
	}
	s, err := web.New(pool, cfg)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("web listening", "addr", cfg.Listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func runWorker(ctx context.Context, cfg *config.Config) error {
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := waitMigrated(ctx, pool); err != nil {
		return err
	}
	if err := db.CheckMode(ctx, pool, cfg.DemoMode); err != nil {
		return err
	}
	return worker.New(pool, cfg).Run(ctx)
}

func runMigrate(ctx context.Context, cfg *config.Config) error {
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	done, err := db.MigrateMode(ctx, pool, cfg.DemoMode)
	if err != nil {
		return err
	}
	slog.Info("migrations applied", "new", done)
	if cfg.DemoMode {
		return db.SeedDemo(ctx, pool)
	}
	n, err := seed.Sources(ctx, pool)
	if err != nil {
		return err
	}
	slog.Info("built-in sources seeded", "inserted", n)
	if fixed, err := ingest.RepairSearchVectors(ctx, pool); err != nil {
		return fmt.Errorf("repair search vectors: %w", err)
	} else if fixed > 0 {
		slog.Info("rebuilt missing search vectors", "resources", fixed)
	}

	if n, err := ingest.IndexLanguages(ctx, pool); err != nil {
		return fmt.Errorf("index resource languages: %w", err)
	} else if n > 0 {
		slog.Info("indexed resource languages", "count", n)
	}
	pass := cfg.BootstrapPasswd
	if pass == "" {
		return nil // First administrator is created at /setup.
	}
	if created, err := web.EnsureDefaultAdmin(ctx, pool, cfg.BootstrapAdmin, pass); err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	} else if created {
		slog.Info("initial admin created; use the configured password or run admin reset locally")
	}
	return nil
}

func genPassword() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func runAdmin(ctx context.Context, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: linkradar admin <create|reset> --username NAME [--password PASS]")
	}
	fs := flag.NewFlagSet("admin", flag.ExitOnError)
	user := fs.String("username", "admin", "admin username")
	pass := fs.String("password", "", "password (generated when empty)")
	mustChange := fs.Bool("must-change", false, "the password must be changed at the next login")
	_ = fs.Parse(args[1:])
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	p := *pass
	generated := p == ""
	if generated {
		p = genPassword()
	}
	if *mustChange {
		if err := web.SetAdminPassword(ctx, pool, *user, p, true); err != nil {
			return err
		}
		fmt.Printf("admin user %s saved; the password must be changed at the next login\n", *user)
		return nil
	}
	created, err := web.EnsureAdmin(ctx, pool, *user, p, args[0] == "reset")
	if err != nil {
		return err
	}
	if args[0] == "create" && !created {
		return fmt.Errorf("user %q already exists (use `linkradar admin reset`)", *user)
	}
	if generated {
		fmt.Printf("admin user: %s\npassword:   %s\n(shown once; store it in your password manager)\n", *user, p)
	} else {
		fmt.Printf("admin user %s saved\n", *user)
	}
	return nil
}

func runCheck(ctx context.Context, cfg *config.Config) error {
	ok := true
	report := func(name string, err error, detail string) {
		if err != nil {
			ok = false
			fmt.Printf("[FAIL] %s: %v\n", name, err)
		} else {
			fmt.Printf("[ OK ] %s %s\n", name, detail)
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pool, err := db.Connect(cctx, cfg.DatabaseURL)
	report("database", err, "")
	if err == nil {
		defer pool.Close()
		pending, err := db.Pending(cctx, pool)
		if err == nil && len(pending) > 0 {
			err = fmt.Errorf("pending migrations: %s", strings.Join(pending, ","))
		}
		report("migrations", err, "")
	}
	if cfg.InternalToken == "" {
		fmt.Println("[INFO] internal ingest API disabled (LR_INTERNAL_TOKEN empty)")
	}
	if !ok {
		return errors.New("checks failed")
	}
	return nil
}

func runObserve(ctx context.Context, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("observe", flag.ExitOnError)
	hours := fs.Int("hours", 24, "report window in hours")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	return observe.Report(ctx, pool, time.Duration(*hours)*time.Hour, *asJSON, os.Stdout)
}

func runDemo(ctx context.Context, cfg *config.Config, args []string) error {
	if !cfg.DemoMode {
		return errors.New("demo-load requires LR_DEMO_MODE=true (test data must be explicitly enabled)")
	}
	if len(args) > 0 {
		return errors.New("demo accepts bundled samples only")
	}
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	return db.SeedDemo(ctx, pool)
}

// runSearch runs the netdisk aggregate search for a keyword without touching the database
// (diagnostics: which engines answer from this network, how fast, how many results).
func runSearch(ctx context.Context, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: linkradar search <keyword> [engine...]")
	}
	engines := netsearch.All()
	if len(args) > 1 {
		byID := netsearch.ByID(engines)
		engines = nil
		for _, id := range args[1:] {
			if e, ok := byID[id]; ok {
				engines = append(engines, e)
			}
		}
	}
	c := &netsearch.Client{Fetch: fetch.New(nil, cfg.FetchMaxBytes, cfg.UserAgent, cfg.AllowPrivateFetch, cfg.FetchProxy)}
	start := time.Now()
	netsearch.Run(ctx, c, engines, args[0], 40*time.Second, func(e netsearch.Engine, hits []netsearch.Hit, rep netsearch.EngineReport) {
		fmt.Printf("%6.1fs  %-10s %4d  %s\n", time.Since(start).Seconds(), e.ID(), len(hits), rep.Error)
		for i, h := range hits {
			if i >= 2 {
				break
			}
			fmt.Printf("          · %s  %s %s\n", h.Title, h.Links[0].URI, h.Links[0].Code)
		}
	})
	return nil
}

// runCheckLink checks share links from the command line (diagnostics).
func runCheckLink(ctx context.Context, cfg *config.Config, args []string) error {
	c := &linkcheck.Checker{Fetch: fetch.New(nil, cfg.FetchMaxBytes, cfg.UserAgent, cfg.AllowPrivateFetch, cfg.FetchProxy)}
	for _, a := range args {
		u, code, _ := strings.Cut(a, " ")
		r := c.Check(ctx, u, code)
		fmt.Printf("%-10s %s  %s\n", r.State, a, r.Summary)
	}
	return nil
}
