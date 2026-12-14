package bootstrap

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/opsmetrics"
)

type operatorMetrics struct {
	*opsmetrics.Server
	ping atomic.Pointer[func(context.Context) error]
}

// startOperatorMetrics serves /metrics on a loopback-only address. An empty address starts nothing.
// codename_database_up reads 0 until the role hands its pool to observeDatabase.
func startOperatorMetrics(ctx context.Context, role, address string) (*operatorMetrics, error) {
	if address == "" {
		return nil, nil
	}
	if opsmetrics.ValidateAddress(address) != nil {
		return nil, errProductConfig
	}
	metrics := &operatorMetrics{}
	var registry opsmetrics.Registry
	registry.Register(opsmetrics.Process(role, time.Now()))
	registry.Register(opsmetrics.DatabaseUp(ctx, metrics.pingDatabase, time.Now))
	server, err := registry.Start(ctx, address)
	if err != nil {
		return nil, err
	}
	metrics.Server = server
	return metrics, nil
}

// Close stops serving. A nil receiver is a no-op.
func (m *operatorMetrics) Close() {
	if m != nil {
		m.Server.Close()
	}
}

// observeDatabase points codename_database_up at the role's current pool. A nil receiver is a no-op.
func (m *operatorMetrics) observeDatabase(store *postgres.Store) {
	if m != nil {
		ping := store.Ping
		m.ping.Store(&ping)
	}
}

func (m *operatorMetrics) pingDatabase(ctx context.Context) error {
	ping := m.ping.Load()
	if ping == nil {
		return errors.New("database pool is not open")
	}
	return (*ping)(ctx)
}
