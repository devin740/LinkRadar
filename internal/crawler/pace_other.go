//go:build !unix && !windows

package crawler

import "time"

func workerCPU() time.Duration { return 0 }
