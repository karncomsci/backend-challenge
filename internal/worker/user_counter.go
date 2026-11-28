// Package worker holds background tasks that run alongside the API.
package worker

import (
	"context"
	"log/slog"
	"time"
)

// UserCounter reports the total number of Users.
type UserCounter interface {
	Count(ctx context.Context) (int64, error)
}

// RunUserCounter logs the total number of Users once per interval. It blocks
// until ctx is cancelled, so callers run it in a goroutine.
func RunUserCounter(ctx context.Context, counter UserCounter, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			total, err := counter.Count(ctx)
			if err != nil {
				// A failed count must not stop the worker; the next tick retries.
				logger.Error("count users failed", "error", err)
				continue
			}
			logger.Info("user count", "total", total)
		}
	}
}
