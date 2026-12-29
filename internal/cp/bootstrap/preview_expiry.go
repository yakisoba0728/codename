package bootstrap

import (
	"context"
	"log/slog"
	"time"
)

func runPreviewExpiry(ctx context.Context, expire func(context.Context) error) error {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		cycle, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := expire(cycle)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "preview expiry incomplete, retrying on next sweep")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}
