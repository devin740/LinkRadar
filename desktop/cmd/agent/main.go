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
	if e = agent.Run(ctx, root, filepath.Join(filepath.Dir(exe), "pgsql", "bin"), launch); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
