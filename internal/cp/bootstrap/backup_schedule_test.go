package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/log"
	"github.com/codename-dev/codename/internal/platform/redact"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type scriptedBackupScheduler struct {
	mu     sync.Mutex
	passes []func() ([]postgres.ScheduledBackup, error)
	actors []ports.Principal
	done   chan struct{}
}

func (s *scriptedBackupScheduler) ScheduleDailyBackups(_ context.Context, _ ports.ID, actor ports.Principal, ids ports.IDSource) ([]postgres.ScheduledBackup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ids == nil {
		return nil, errcode.REQ006
	}
	s.actors = append(s.actors, actor)
	pass := len(s.actors) - 1
	// The scheduler logs a pass before it asks for the next one, so the call after the last scripted pass proves
	// that pass was reported; closing earlier lets stop() cancel the scheduler before it logs the last result.
	if pass == len(s.passes) {
		close(s.done)
	}
	if pass >= len(s.passes) {
		return nil, nil
	}
	return s.passes[pass]()
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestBackupSchedulerRunsAsSystemAndReportsChanges(t *testing.T) {
	installation, policy, operation := work.ID{1}, work.ID{2}, work.ID{3}
	blocked := func(code errcode.Code) func() ([]postgres.ScheduledBackup, error) {
		return func() ([]postgres.ScheduledBackup, error) {
			return []postgres.ScheduledBackup{{Policy: policy, Blocked: code}}, nil
		}
	}
	store := &scriptedBackupScheduler{done: make(chan struct{}), passes: []func() ([]postgres.ScheduledBackup, error){
		blocked(errcode.BACKUP002), blocked(errcode.BACKUP002),
		func() ([]postgres.ScheduledBackup, error) { return nil, errors.New("database unavailable") },
		func() ([]postgres.ScheduledBackup, error) { return nil, errors.New("database unavailable") },
		blocked(errcode.BACKUP002),
		func() ([]postgres.ScheduledBackup, error) {
			return []postgres.ScheduledBackup{{Policy: policy, Operation: operation, Slot: time.Unix(0, 0)}}, nil
		},
		blocked(errcode.PLATFORM002),
	}}
	var output lockedBuffer
	stop := runBackupScheduler(context.Background(), store, installation, log.New(&output, slog.LevelInfo, redact.Redactor{}), time.Millisecond)
	select {
	case <-store.done:
	case <-time.After(10 * time.Second):
		t.Fatal("scheduler did not repeat its passes")
	}
	stop()
	for _, actor := range store.actors {
		if actor.Kind() != model.SubjectSystem || actor.ID() != model.SubjectID(installation) {
			t.Fatalf("scheduler ran as %v", actor)
		}
	}
	logged := output.String()
	for phase, want := range map[string]int{`"phase":"blocked"`: 2, `"phase":"failed"`: 1, `"phase":"admitted"`: 1} {
		if got := strings.Count(logged, phase); got != want {
			t.Fatalf("%s logged %d times, want %d:\n%s", phase, got, want, logged)
		}
	}
	if !strings.Contains(logged, string(errcode.PLATFORM002)) || !strings.Contains(logged, operation.String()) {
		t.Fatalf("scheduler log omitted the blocked code or operation:\n%s", logged)
	}
}

func TestBackupSchedulerStopsWithoutStore(t *testing.T) {
	startBackupScheduler(context.Background(), nil, work.ID{1}, log.New(&bytes.Buffer{}, slog.LevelInfo, redact.Redactor{}))()
}
