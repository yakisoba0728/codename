package bootstrap

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/codename-dev/codename/internal/agent/journal"
	"github.com/codename-dev/codename/internal/agent/session"
	"github.com/codename-dev/codename/internal/agent/spool"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

const (
	// DefaultWorkloadLogBytes is the per-app/service spool bound used when no setting is given.
	DefaultWorkloadLogBytes = 4 << 20
	// WorkloadLogsOff is the explicit setting that turns Docker workload log collection off.
	WorkloadLogsOff = -1
)

// resolveWorkloadLogBytes maps a configured value to the spool bound: zero
// means unset and takes the default, a negative value turns collection off,
// and a positive value is used as given (the spool rejects out-of-range bounds).
func resolveWorkloadLogBytes(configured int) int {
	switch {
	case configured == 0:
		return DefaultWorkloadLogBytes
	case configured < 0:
		return 0
	}
	return configured
}

type workloadLogSources struct {
	engine   workloadEngine
	agent    work.ID
	maxBytes int
}

// The collector outlives individual gateway connections. A local spool
// failure must not prevent this node from accepting work.
func (w *workloadLogSources) start(ctx context.Context, local *journal.Journal, journalPath string) (*workloadLogManager, func()) {
	if w == nil || w.maxBytes == 0 || local == nil || !filepath.IsAbs(journalPath) {
		return nil, func() {}
	}
	manager, err := openWorkloadLogManager(workloadLogConfig{Agent: w.agent,
		Directory: filepath.Join(filepath.Dir(journalPath), "workload-logs"), MaxBytes: w.maxBytes,
		Scopes: local, Engine: w.engine})
	if err != nil {
		slog.WarnContext(ctx, "workload log sources unavailable", "reason", "spool")
		return nil, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		manager.run(ctx)
	}()
	return manager, func() {
		cancel()
		<-done
	}
}

// Keep manual and discovered sources usable together, routing by the signed epoch.
func workloadReplay(client LogClient, logs *workloadLogManager, fixed *spool.Spool) session.LogReplay {
	if logs == nil && fixed == nil {
		return nil
	}
	return func(ctx context.Context, grant *agentwire.DataStreamGrant, expires time.Time,
		sign func(context.Context, agentwire.Message) error,
	) error {
		if grant == nil || grant.Cursor == nil {
			return agentwire.ErrFrame
		}
		epoch, err := work.ParseID(grant.Cursor.SpoolEpoch)
		if err != nil {
			return agentwire.ErrFrame
		}
		queue := fixed
		if logs != nil {
			if found := logs.Source(epoch); found != nil {
				queue = found
			}
		}
		return LogReplay{Client: client, Source: queue}.ReplayGrant(ctx, grant, expires, sign)
	}
}
