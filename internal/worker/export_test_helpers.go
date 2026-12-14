package worker

import (
	"context"

	"github.com/devin740/LinkRadar/internal/jobs"
)

// RunJobForTest runs one claimed job synchronously (used by acceptance tests).
func RunJobForTest(ctx context.Context, rt *Runtime, j *jobs.Job) { rt.runJob(ctx, j) }

// ScheduleTickForTest runs one scheduler tick.
func ScheduleTickForTest(ctx context.Context, rt *Runtime) error { return rt.scheduleTick(ctx) }
