package bootstrap

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/agent/journal"
	"github.com/codename-dev/codename/internal/agent/spool"
	"github.com/codename-dev/codename/internal/platform/work"
)

func wlID(t *testing.T, value string) work.ID {
	t.Helper()
	parsed, err := work.ParseID(value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

type fakeWorkloadScopes struct {
	mu     sync.Mutex
	scopes []journal.WorkloadScope
}

func (f *fakeWorkloadScopes) WorkloadScopes(context.Context) ([]journal.WorkloadScope, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.scopes), nil
}

func (f *fakeWorkloadScopes) set(scopes ...journal.WorkloadScope) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scopes = scopes
}

// fakeWorkloadEngine replays every line at or after since, like the workloadEngine's inclusive since.
type fakeWorkloadEngine struct {
	mu      sync.Mutex
	lines   map[work.ID][]docker.LogLine
	follows map[work.ID]int
	active  int
}

func (f *fakeWorkloadEngine) FollowWorkloadLogs(ctx context.Context, scope docker.LogSource, resume func(string) (time.Time, error), emit func([]docker.LogLine) error) error {
	since, err := resume(scope.Resource.String())
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.follows[scope.Resource]++
	f.active++
	defer func() { f.mu.Lock(); f.active--; f.mu.Unlock() }()
	var lines []docker.LogLine
	for _, line := range f.lines[scope.Resource] {
		if !line.At.Before(since) {
			lines = append(lines, line)
		}
	}
	f.mu.Unlock()
	if len(lines) > 0 {
		if err := emit(lines); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeWorkloadEngine) add(resource work.ID, lines ...docker.LogLine) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lines[resource] = append(f.lines[resource], lines...)
}

func (f *fakeWorkloadEngine) count(resource work.ID) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.follows[resource]
}

func spooledWorkload(t *testing.T, queue *spool.Spool, epoch work.ID) []string {
	t.Helper()
	page, err := queue.Read(spool.Cursor{Epoch: epoch}, spool.MaxBatch)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, 0, len(page.Entries))
	for _, entry := range page.Entries {
		texts = append(texts, entry.Text)
	}
	return texts
}

func eventuallyWorkload(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("조건을 기다리다 시간 초과")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type workloadHarness struct {
	scopes *fakeWorkloadScopes
	engine *fakeWorkloadEngine
	config workloadLogConfig
}

func startWorkloadLogs(t *testing.T, h workloadHarness) (*workloadLogManager, func()) {
	t.Helper()
	manager, err := openWorkloadLogManager(h.config)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		manager.run(ctx)
	}()
	return manager, func() { cancel(); <-done }
}

func TestWorkloadLogsResumeWithoutDuplicatesAndCloseOnRetire(t *testing.T) {
	agent := wlID(t, "00000000-0000-4000-8000-000000000001")
	scope := journal.WorkloadScope{
		Resource: wlID(t, "00000000-0000-4000-8000-000000000002"), Revision: wlID(t, "00000000-0000-4000-8000-000000000003"),
		Application: wlID(t, "00000000-0000-4000-8000-000000000004"), Service: wlID(t, "00000000-0000-4000-8000-000000000005"),
	}
	epoch := work.WorkloadLogEpoch(agent, scope.Application, scope.Service)
	base := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	h := workloadHarness{scopes: &fakeWorkloadScopes{}, engine: &fakeWorkloadEngine{lines: map[work.ID][]docker.LogLine{}, follows: map[work.ID]int{}}}
	h.config = workloadLogConfig{Agent: agent, Directory: filepath.Join(t.TempDir(), "workload-logs"), MaxBytes: spool.MinBytes, Scopes: h.scopes, Engine: h.engine, Poll: 20 * time.Millisecond}

	manager, stop := startWorkloadLogs(t, h)
	time.Sleep(60 * time.Millisecond)
	if manager.Source(epoch) != nil || h.engine.count(scope.Resource) != 0 {
		t.Fatal("범위가 빈 저널이 원천을 엶")
	}
	h.engine.add(scope.Resource, docker.LogLine{At: base, Text: "one"}, docker.LogLine{At: base, Text: "two", Stderr: true}, docker.LogLine{At: base.Add(time.Second), Text: "three"})
	h.scopes.set(scope)
	eventuallyWorkload(t, func() bool { q := manager.Source(epoch); return q != nil && len(spooledWorkload(t, q, epoch)) == 3 })
	stop()

	// The same timestamp as the last spooled line arrives again after restart together with new output.
	h.engine.add(scope.Resource, docker.LogLine{At: base.Add(time.Second), Text: "four"}, docker.LogLine{At: base.Add(2 * time.Second), Text: "five", Stderr: true})
	manager, stop = startWorkloadLogs(t, h)
	defer stop()
	eventuallyWorkload(t, func() bool { q := manager.Source(epoch); return q != nil && len(spooledWorkload(t, q, epoch)) == 5 })
	time.Sleep(60 * time.Millisecond)
	if got := spooledWorkload(t, manager.Source(epoch), epoch); !slices.Equal(got, []string{"[stdout] one", "[stderr] two", "[stdout] three", "[stdout] four", "[stderr] five"}) {
		t.Fatalf("재시작 뒤 스풀: %q", got)
	}
	h.scopes.set()
	eventuallyWorkload(t, func() bool { h.engine.mu.Lock(); defer h.engine.mu.Unlock(); return h.engine.active == 0 })
}

func TestWorkloadLogsStayOffWithoutASpoolBound(t *testing.T) {
	ctx := context.Background()
	agent := wlID(t, "00000000-0000-4000-8000-000000000001")
	path := filepath.Join(t.TempDir(), "journal.db")
	local, err := journal.Open(ctx, path, agent.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = local.Close() }()
	sources := &workloadLogSources{engine: &fakeWorkloadEngine{}, agent: agent}
	manager, stop := sources.start(ctx, local, path)
	defer stop()
	if manager != nil {
		t.Fatal("workload logs were collected without a configured spool bound")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "workload-logs")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("workload log spool directory exists without a configured spool bound: %v", err)
	}
}

func TestWorkloadResumeAfterAckWithInterleavedEqualTimes(t *testing.T) {
	agent, app, service := work.ID{1}, work.ID{2}, work.ID{3}
	epoch := work.WorkloadLogEpoch(agent, app, service)
	cfg := workloadLogConfig{Agent: agent, Directory: filepath.Join(t.TempDir(), "workload-logs"), MaxBytes: spool.MinBytes,
		Scopes: &fakeWorkloadScopes{}, Engine: &fakeWorkloadEngine{}}
	open := func() *spool.Spool {
		manager, err := openWorkloadLogManager(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(manager.close)
		q, err := manager.spool(journal.WorkloadScope{Application: app, Service: service})
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	base := time.Now().UTC()
	initial := []docker.LogLine{{At: base.Add(time.Nanosecond), Text: "out"}, {At: base, Text: "err", Stderr: true}, {At: base, Text: "err", Stderr: true}}
	q := open()
	first := workloadReader{queue: q}
	if since, err := first.resume("id"); err != nil || !since.IsZero() {
		t.Fatalf("initial = %v, %v", since, err)
	}
	if err := first.append(initial); err != nil {
		t.Fatal(err)
	}
	cursor := spool.Cursor{Epoch: epoch, NextOffset: 3}
	if err := q.Ack(cursor); err != nil {
		t.Fatal(err)
	}
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	q = open()
	restarted := workloadReader{queue: q}
	if since, err := restarted.resume("id"); err != nil || !since.Equal(base) {
		t.Fatalf("resume = %v, %v", since, err)
	}
	for _, line := range append(initial, initial[2], initial[0]) {
		if err := restarted.append([]docker.LogLine{line}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := q.Read(cursor, spool.MaxBatch)
	if err != nil || len(page.Entries) != 2 || page.Entries[0].Text != "[stderr] err" || !page.Entries[0].At.Equal(base) ||
		page.Entries[1].Text != "[stdout] out" || !page.Entries[1].At.Equal(base.Add(time.Nanosecond)) {
		t.Fatalf("replay = %+v, %v", page, err)
	}
	if since, err := restarted.resume("replacement"); err != nil || !since.IsZero() {
		t.Fatalf("new ID reused cursor %v, %v", since, err)
	}
}

func TestWorkloadResumePreservesFirstLineOfOtherStream(t *testing.T) {
	for _, knownStderr := range []bool{false, true} {
		name := "stdout"
		if knownStderr {
			name = "stderr"
		}
		t.Run(name, func(t *testing.T) {
			checkOtherStreamResume(t, knownStderr)
		})
	}
}

func checkOtherStreamResume(t *testing.T, knownStderr bool) {
	t.Helper()
	agent, app, service := work.ID{1}, work.ID{2}, work.ID{3}
	manager, err := openWorkloadLogManager(workloadLogConfig{
		Agent: agent, Directory: filepath.Join(t.TempDir(), "workload-logs"), MaxBytes: spool.MinBytes,
		Scopes: &fakeWorkloadScopes{}, Engine: &fakeWorkloadEngine{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.close()
	q, err := manager.spool(journal.WorkloadScope{Application: app, Service: service})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	known := docker.LogLine{At: base.Add(time.Second), Text: "saved", Stderr: knownStderr}
	unread := docker.LogLine{At: base, Text: "earlier", Stderr: !knownStderr}
	first := workloadReader{queue: q}
	if _, err := first.resume("id"); err != nil {
		t.Fatal(err)
	}
	if err := first.append([]docker.LogLine{known, known}); err != nil {
		t.Fatal(err)
	}
	cursor := spool.Cursor{Epoch: work.WorkloadLogEpoch(agent, app, service), NextOffset: 2}
	if err := q.Ack(cursor); err != nil {
		t.Fatal(err)
	}
	restarted := workloadReader{queue: q}
	if since, err := restarted.resume("id"); err != nil || !since.IsZero() {
		t.Fatalf("한쪽만 수신한 재개 시각 = %v, %v", since, err)
	}
	if err := restarted.append([]docker.LogLine{known, known}); err != nil || restarted.advanced {
		t.Fatalf("재전송만으로 재개 위치가 변경됐습니다: %v", err)
	}
	if err := restarted.append([]docker.LogLine{unread}); err != nil || !restarted.advanced {
		t.Fatalf("다른 출력 경로의 첫 줄을 받지 못했습니다: %v", err)
	}
	page, err := q.Read(cursor, spool.MaxBatch)
	if err != nil || len(page.Entries) != 1 || !page.Entries[0].At.Equal(base) {
		t.Fatalf("새로 받은 로그 = %+v, %v", page, err)
	}
	if since, err := restarted.resume("id"); err != nil || !since.Equal(base) {
		t.Fatalf("양쪽을 수신한 재개 시각 = %v, %v", since, err)
	}
}

func TestResolveWorkloadLogBytes(t *testing.T) {
	for name, tc := range map[string]struct{ configured, want int }{
		"absent":       {0, DefaultWorkloadLogBytes},
		"explicit off": {WorkloadLogsOff, 0},
		"any negative": {-7, 0},
		"explicit":     {65536, 65536},
		"maximum":      {spool.MaxBytes, spool.MaxBytes},
	} {
		if got := resolveWorkloadLogBytes(tc.configured); got != tc.want {
			t.Errorf("%s: resolve(%d) = %d, want %d", name, tc.configured, got, tc.want)
		}
	}
	if DefaultWorkloadLogBytes != 4194304 {
		t.Fatalf("default bound %d", DefaultWorkloadLogBytes)
	}
}

func TestWorkloadLogsOutOfRangeBoundStaysOffAndKeepsAccepting(t *testing.T) {
	ctx := context.Background()
	agent := wlID(t, "00000000-0000-4000-8000-000000000001")
	path := filepath.Join(t.TempDir(), "journal.db")
	local, err := journal.Open(ctx, path, agent.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = local.Close() }()
	for _, configured := range []int{spool.MinBytes - 1, spool.MaxBytes + 1} {
		sources := &workloadLogSources{engine: &fakeWorkloadEngine{}, agent: agent, maxBytes: resolveWorkloadLogBytes(configured)}
		manager, stop := sources.start(ctx, local, path)
		stop()
		if manager != nil {
			t.Fatalf("collection started with out-of-range bound %d", configured)
		}
	}
}

func TestDefaultWorkloadLogBoundStartsCollection(t *testing.T) {
	ctx := context.Background()
	agent := wlID(t, "00000000-0000-4000-8000-000000000001")
	path := filepath.Join(t.TempDir(), "journal.db")
	local, err := journal.Open(ctx, path, agent.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = local.Close() }()
	sources := &workloadLogSources{engine: &fakeWorkloadEngine{}, agent: agent, maxBytes: resolveWorkloadLogBytes(0)}
	manager, stop := sources.start(ctx, local, path)
	defer stop()
	if manager == nil {
		t.Fatal("collection stayed off with the default bound")
	}
}
