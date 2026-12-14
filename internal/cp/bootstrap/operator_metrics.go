package bootstrap

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/platform/opsmetrics"
)

// startOperatorMetrics serves /metrics on a loopback-only address. An empty address starts nothing.
func startOperatorMetrics(ctx context.Context, role, address string) (*opsmetrics.Server, error) {
	if address == "" {
		return nil, nil
	}
	if opsmetrics.ValidateAddress(address) != nil {
		return nil, errProductConfig
	}
	var registry opsmetrics.Registry
	registry.Register(opsmetrics.Process(role, time.Now()))
	return registry.Start(ctx, address)
}
