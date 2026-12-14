package bootstrap

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/codename-dev/codename/internal/platform/lifecycle"
	"github.com/codename-dev/codename/internal/platform/opsmetrics"
)

type operatorMetrics struct {
	address string
	server  *http.Server
	task    *lifecycle.Task
}

// startOperatorMetrics serves /metrics on a loopback-only address. An empty address starts nothing.
func startOperatorMetrics(ctx context.Context, role, address string) (*operatorMetrics, error) {
	if address == "" {
		return nil, nil
	}
	if opsmetrics.ValidateAddress(address) != nil {
		return nil, errProductConfig
	}
	var registry opsmetrics.Registry
	registry.Register(opsmetrics.Process(role, time.Now()))
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: registry.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return &operatorMetrics{address: listener.Addr().String(), server: server, task: lifecycle.Start(func() error {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})}, nil
}

func (m *operatorMetrics) close() {
	if m == nil {
		return
	}
	_ = m.server.Close()
	_ = m.task.Wait()
}
