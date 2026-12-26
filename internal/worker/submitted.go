package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/jobs"
)

// This slot never waits for the scheduler or the webcrawl cursor. It processes
// one submitted page at a time, without starting another whole publisher run.
func (rt *Runtime) submittedLoop(ctx context.Context, slot int) {
	for ctx.Err() == nil {
		done, err := rt.runSubmitted(ctx, slot)
		if err != nil && ctx.Err() == nil {
			slog.Warn("submitted site", "err", err)
			sleep(ctx, 5*time.Second)
		} else if !done {
			sleep(ctx, time.Second)
		}
	}
}

func (rt *Runtime) runSubmitted(ctx context.Context, slot int) (bool, error) {
	st := rt.Settings.Get(ctx)
	if rt.blocked("webcrawl") || st.CollectionPaused || (rt.Desktop && st.DesktopNetworkPaused) {
		return false, nil
	}
	due, err := crawler.SubmissionDue(ctx, rt.Pool)
	if err != nil || !due {
		return false, err
	}
	src, err := rt.LoadSource(ctx, "webcrawl")
	if err != nil || !src.Enabled || slot >= max(1, src.MaxConcurrency) {
		return false, err
	}
	adapter, err := rt.BuildAdapter(src, 0)
	if err != nil {
		return false, err
	}
	web, ok := adapter.(*crawler.Crawler)
	if !ok {
		return false, nil
	}
	web.Cfg.PreferredLanguage = st.CollectionLanguage
	page, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	done, err := web.RunSubmitted(page, src)
	if done && st.LinkCheckEnabled && rt.Cfg.WorkersCheck > 0 {
		_, _, err = jobs.Enqueue(ctx, rt.Pool, checkSpec())
	}
	return done, err
}
