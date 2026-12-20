package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/desktop/internal/agent"
	"github.com/devin740/LinkRadar/desktop/internal/platform"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	var launch platform.Launch
	if json.NewDecoder(os.Stdin).Decode(&launch) != nil {
		return
	}
	go func() { io.Copy(io.Discard, os.Stdin); cancel() }()
	root, e := platform.Root()
	if e != nil {
		return
	}
	exe, e := os.Executable()
	if e != nil {
		return
	}
	bin := filepath.Join(filepath.Dir(exe), "pgsql", "bin")
	if runtime.GOOS == "darwin" && filepath.Base(filepath.Dir(exe)) == "MacOS" {
		// A signed app keeps data and PostgreSQL together under Resources.
		// Development and legacy cross-built bundles still use the adjacent runtime.
		resources := filepath.Join(filepath.Dir(exe), "..", "Resources", "pgsql", "bin")
		if _, err := os.Stat(filepath.Join(resources, "postgres")); err == nil {
			bin = resources
		}
	}
	if e = agent.Run(ctx, root, bin, launch); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
