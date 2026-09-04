package main

import (
	"context"
	"time"
)

// runLoop calls tick immediately, then again every interval, until ctx is
// cancelled — the shutdown seam that lets Windows service mode (see
// service_windows.go) stop the agent cleanly instead of running forever.
func runLoop(ctx context.Context, interval time.Duration, tick func()) {
	tick()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick()
		}
	}
}
