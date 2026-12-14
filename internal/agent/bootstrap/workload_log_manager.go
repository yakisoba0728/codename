package bootstrap

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/agent/journal"
	"github.com/codename-dev/codename/internal/agent/spool"
	"github.com/codename-dev/codename/internal/platform/redact"
	"github.com/codename-dev/codename/internal/platform/work"
)

type workloadScopes interface {
	WorkloadScopes(context.Context) ([]journal.WorkloadScope, error)
}

type workloadEngine interface {
	FollowWorkloadLogs(context.Context, docker.LogSource, func(string) (time.Time, error), func([]docker.LogLine) error) error
}

type workloadLogConfig struct {
	Agent     work.ID
	Directory string
	MaxBytes  int
	Scopes    workloadScopes
	Engine    workloadEngine
	Poll      time.Duration
}

type workloadFollow struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Only the reconcile loop starts or stops followers. Gateway sessions can
// concurrently read a spool while the loop is opening another service.
type workloadLogManager struct {
	config  workloadLogConfig
	mu      sync.Mutex
	spools  map[work.ID]*spool.Spool
	follows map[journal.WorkloadScope]workloadFollow
}

func openWorkloadLogManager(config workloadLogConfig) (*workloadLogManager, error) {
	if config.Agent == (work.ID{}) || !filepath.IsAbs(config.Directory) || config.Scopes == nil || config.Engine == nil ||
		config.MaxBytes < spool.MinBytes || config.MaxBytes > spool.MaxBytes {
		return nil, spool.ErrConfig
	}
	if config.Poll <= 0 {
		config.Poll = 2 * time.Second
	}
	if err := os.Mkdir(config.Directory, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, errors.Join(spool.ErrStorage, err)
	}
	info, err := os.Lstat(config.Directory)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, spool.ErrConfig
	}
	return &workloadLogManager{config: config, spools: map[work.ID]*spool.Spool{}, follows: map[journal.WorkloadScope]workloadFollow{}}, nil
}

func (m *workloadLogManager) Source(epoch work.ID) *spool.Spool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.spools[epoch]
}

func (m *workloadLogManager) run(ctx context.Context) {
	defer m.close()
	ticker := time.NewTicker(m.config.Poll)
	defer ticker.Stop()
	for {
		if err := m.reconcile(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "workload log sources not reconciled", "reason", "journal-or-spool")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *workloadLogManager) reconcile(ctx context.Context) error {
	scopes, err := m.config.Scopes.WorkloadScopes(ctx)
	if err != nil {
		return err
	}
	live := make(map[journal.WorkloadScope]bool, len(scopes))
	active := make(map[work.ID]bool)
	for _, scope := range scopes {
		live[scope] = true
		active[work.WorkloadLogEpoch(m.config.Agent, scope.Application, scope.Service)] = true
	}
	for scope, running := range m.follows {
		if !live[scope] {
			running.cancel()
			<-running.done
			delete(m.follows, scope)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for epoch, q := range m.spools {
		if !active[epoch] {
			_ = q.Close()
			delete(m.spools, epoch)
		}
	}
	var result error
	for scope := range live {
		if _, ok := m.follows[scope]; ok {
			continue
		}
		queue, err := m.spool(scope)
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		followCtx, cancel := context.WithCancel(ctx)
		running := workloadFollow{cancel: cancel, done: make(chan struct{})}
		m.follows[scope] = running
		go func() {
			defer close(running.done)
			m.follow(followCtx, scope, queue)
		}()
	}
	return result
}

func (m *workloadLogManager) spool(scope journal.WorkloadScope) (*spool.Spool, error) {
	epoch := work.WorkloadLogEpoch(m.config.Agent, scope.Application, scope.Service)
	if queue := m.spools[epoch]; queue != nil {
		return queue, nil
	}
	queue, err := spool.OpenEpoch(filepath.Join(m.config.Directory, epoch.String()),
		spool.Scope{Application: scope.Application, Service: scope.Service, Kind: spool.Runtime},
		m.config.MaxBytes, redact.Redactor{}, epoch)
	if err != nil {
		return nil, err
	}
	m.spools[epoch] = queue
	return queue, nil
}

func (m *workloadLogManager) follow(ctx context.Context, scope journal.WorkloadScope, queue *spool.Spool) {
	src := docker.LogSource{Resource: scope.Resource, Revision: scope.Revision, Application: scope.Application, RestartOrdinal: scope.RestartOrdinal}
	delay := m.config.Poll
	for ctx.Err() == nil {
		reader := workloadReader{queue: queue}
		_ = m.config.Engine.FollowWorkloadLogs(ctx, src, reader.resume, reader.append)
		if reader.advanced {
			delay = m.config.Poll
		}
		timer := time.NewTimer(delay)
		// A stopped, single-stream container can return its entire history
		// and immediately close. Back off only on consecutive empty reads.
		if !reader.advanced && delay < 30*time.Second {
			delay = min(2*delay, 30*time.Second)
		}
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

// Docker can interleave the streams with different timestamps. Each has
// its own resume boundary and duplicate count, even across spool batches.
type workloadReader struct {
	queue           *spool.Spool
	current, replay [2]spool.Position
	advanced        bool
}

func (r *workloadReader) resume(container string) (time.Time, error) {
	for i, name := range []string{"stdout", "stderr"} {
		position, err := r.queue.Position(sha256.Sum256([]byte(container + "\x00" + name)))
		if err != nil {
			return time.Time{}, err
		}
		r.current[i], r.replay[i] = position, position
	}
	// Docker has one "since" for both streams. The first unread line of
	// either stream may predate a committed line on the other stream.
	if r.current[0].Seen == 0 || r.current[1].Seen == 0 {
		return time.Time{}, nil
	}
	return time.Unix(0, min(r.current[0].UnixNano, r.current[1].UnixNano)).UTC(), nil
}

func (r *workloadReader) append(lines []docker.LogLine) error {
	inputs := make([]spool.Input, 0, len(lines))
	for _, line := range lines {
		i, prefix := 0, "[stdout] "
		if line.Stderr {
			i, prefix = 1, "[stderr] "
		}
		at := line.At.UnixNano()
		skip := &r.replay[i]
		switch {
		case at < skip.UnixNano:
			continue
		case at == skip.UnixNano && skip.Seen != 0:
			skip.Seen--
			continue
		}
		position := &r.current[i]
		if at != position.UnixNano {
			position.UnixNano, position.Seen = at, 0
		}
		position.Seen++
		inputs = append(inputs, spool.Input{At: line.At, Text: prefix + line.Text})
	}
	if len(inputs) == 0 {
		return nil
	}
	var positions []spool.Position
	for _, p := range r.current {
		if p.Seen != 0 {
			positions = append(positions, p)
		}
	}
	_, err := r.queue.AppendWithPositions(inputs, positions...)
	if err == nil {
		r.advanced = true
	}
	return err
}

func (m *workloadLogManager) close() {
	for _, running := range m.follows {
		running.cancel()
		<-running.done
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for epoch, queue := range m.spools {
		_ = queue.Close()
		delete(m.spools, epoch)
	}
}
