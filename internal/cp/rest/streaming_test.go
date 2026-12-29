package rest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type logPagePolicy struct {
	checks int
	deny   bool
}

func (p *logPagePolicy) Authorize(context.Context, model.TenantScope, work.ID, observability.Permission, observability.Target) error {
	p.checks++
	if p.deny {
		return errcode.AUTH002
	}
	return nil
}

func TestLogPageAccessChecksDistinctSelectionsAndRevocation(t *testing.T) {
	policy := new(logPagePolicy)
	page := logPageAccess{policy: policy}
	scope, access := model.TenantScope{}, work.ID{1}
	target := observability.Target{Application: work.ID{2}, Service: "web"}
	check := func() error { return page.Authorize(t.Context(), scope, access, observability.ReadLogs, target) }
	for range 1000 {
		if err := check(); err != nil {
			t.Fatal(err)
		}
	}
	if policy.checks != 1 {
		t.Fatalf("repeated checks for a single selection: %d", policy.checks)
	}
	if err := page.Authorize(t.Context(), scope, work.ID{3}, observability.ReadLogs, target); !errors.Is(err, errcode.AUTH002) {
		t.Fatalf("another identity shared a page: %v", err)
	}
	target.Service = "api"
	policy.deny = true
	if err := check(); !errors.Is(err, errcode.AUTH002) {
		t.Fatalf("new selection skipped authorization: %v", err)
	}
	policy.deny = false
	if err := check(); err != nil {
		t.Fatal(err)
	}
	if err := page.recheck(t.Context()); err != nil || policy.checks != 5 {
		t.Fatalf("checks after final authorization = %d, err = %v", policy.checks, err)
	}
	policy.deny = true
	if err := page.recheck(t.Context()); !errors.Is(err, errcode.AUTH002) {
		t.Fatalf("buffered page survived revocation: %v", err)
	}
}

type gapHistory struct{ at time.Time }

func (h gapHistory) Bounds(context.Context, observability.Filter) (observability.Bounds, error) {
	return observability.Bounds{Head: 66}, nil
}

func (h gapHistory) Next(_ context.Context, f observability.Filter, after, through uint64) (observability.Item, error) {
	if after == 65 {
		return (observability.Records{}).Log(after+1, f.Target, h.at, observability.RuntimeLog, "after gap", false)
	}
	return (observability.Records{}).Gap(after+1, f.Target, h.at, observability.SpoolGap)
}

func newLogStreamFixture(t *testing.T, source observability.Source, policy observability.Authorizer) (*observability.Service, observability.Request) {
	t.Helper()
	scope := model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}, ProjectID: work.ID{3}, EnvironmentID: work.ID{4}}
	subject, err := model.NewSubject(model.SubjectID{5}, model.SubjectAutomation)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := model.NewTenantScope(subject, work.ScopeEnvironment, scope)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := observability.NewService(source, policy, clock.Real{}, [32]byte{1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return svc, observability.Request{Tenant: tenant, AccessID: work.ID{6}, Target: observability.Target{Scope: scope, Application: work.ID{7}, Service: "web"}}
}

func TestLogPageCursorSurvivesDeadlineAndGapLimit(t *testing.T) {
	at := time.Now().Add(-time.Second).UTC()
	svc, req := newLogStreamFixture(t, gapHistory{at}, new(logPagePolicy))
	read := func(ctx context.Context) server.GetAppLogs200JSONResponse {
		t.Helper()
		stream, err := svc.Open(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		result, err := readLogPage(ctx, stream)
		if err != nil {
			t.Fatal(err)
		}
		page := result.(server.GetAppLogs200JSONResponse)
		if page.Cursor == nil || *page.Cursor == req.Cursor {
			t.Fatal("page did not advance its cursor")
		}
		req.Cursor = *page.Cursor
		return page
	}
	short, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	first := read(short)
	if !first.Truncated || first.Gaps == nil || len(*first.Gaps) != 1 {
		t.Fatal("near-deadline page did not preserve a resumable prefix")
	}
	if gap := (*first.Gaps)[0]; gap.Kind != "gap" || gap.Reason != "spool-limit" || gap.At != at || gap.Cursor != *first.Cursor {
		t.Fatalf("gap metadata changed: %+v", gap)
	}
	middle := read(t.Context())
	if !middle.Truncated || middle.Gaps == nil || len(*middle.Gaps) != 64 {
		t.Fatal("gap-limited page did not return all 64 gaps")
	}
	last := read(t.Context())
	if last.Truncated || last.Gaps != nil || len(last.Items) != 1 || last.Items[0].Entry.Text != "after gap" {
		t.Fatal("gap pagination skipped or repeated data")
	}
	if row := last.Items[0]; row.Kind != "log" || row.At != at || row.Cursor != *last.Cursor || deref(row.Stream) != "runtime" || deref(row.Service) != "web" {
		t.Fatalf("log metadata changed: %+v", row)
	}
}

func TestStreamRejectsExplicitZeroFiltersBeforeReading(t *testing.T) {
	s := &strictServer{}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.Header.Set("Accept", observability.NDJSONContentType)
	ctx := context.WithValue(r.Context(), streamRequestKey{}, r)
	for _, p := range []server.GetAppLogsParams{{ReleaseRef: new(server.UID)}, {From: new(time.Time)}, {Until: new(time.Time)}} {
		if _, err := s.getAppLogs(ctx, server.GetAppLogsRequestObject{Params: p}); !errors.Is(err, errcode.REQ001) {
			t.Errorf("logs %+v: %v", p, err)
		}
	}
	s.deps.ReadOperation = func(context.Context, ports.Principal, model.ScopeRef, work.ID, work.ID) (OperationView, error) {
		t.Fatal("invalid time reached operation lookup")
		return OperationView{}, nil
	}
	req := server.StreamOperationRequestObject{Params: server.StreamOperationParams{From: new(time.Time)}}
	if _, err := s.streamOperation(ctx, req); !errors.Is(err, errcode.REQ001) {
		t.Fatalf("operation time: %v", err)
	}
}

type interruptedLogHistory struct{ gapHistory }

func (h interruptedLogHistory) Next(ctx context.Context, f observability.Filter, after, through uint64) (observability.Item, error) {
	if after != 0 {
		return observability.Item{}, observability.ErrSource
	}
	return h.gapHistory.Next(ctx, f, after, through)
}

func TestLogPageDiscardsBufferedPrefixOnSourceError(t *testing.T) {
	source := interruptedLogHistory{gapHistory{time.Now().Add(-time.Second)}}
	svc, req := newLogStreamFixture(t, source, new(logPagePolicy))
	stream, err := svc.Open(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if page, err := readLogPage(t.Context(), stream); page != nil || !errors.Is(err, errcode.PLATFORM002) {
		t.Fatalf("partial page escaped after a source failure: %v, %v", page, err)
	}
}

type streamWriterProbe struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
	flushes   int
	writes    int
	failFlush int
	short     bool
}

func (w *streamWriterProbe) SetWriteDeadline(at time.Time) error {
	w.deadlines = append(w.deadlines, at)
	return nil
}

func (w *streamWriterProbe) FlushError() error {
	w.flushes++
	if w.flushes == w.failFlush {
		return io.ErrClosedPipe
	}
	return nil
}

func (w *streamWriterProbe) Write(line []byte) (int, error) {
	w.writes++
	if w.short {
		return len(line) - 1, nil
	}
	return w.ResponseRecorder.Write(line)
}

func TestStreamStopsOnTransportFailureAndClearsIdleDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name                string
		failFlush           int
		short               bool
		wantWrites, flushes int
	}{
		{name: "header flush", failFlush: 1, flushes: 1},
		{name: "short line", short: true, wantWrites: 1, flushes: 1},
		{name: "line flush", failFlush: 2, wantWrites: 1, flushes: 2},
		{name: "two gaps and end", wantWrites: 3, flushes: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := new(logPagePolicy)
			svc, req := newLogStreamFixture(t, gapHistory{time.Now().Add(-time.Second)}, policy)
			req.Limit = 2
			stream, err := svc.Open(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			released := 0
			response := streamResponse{ctx: t.Context(), stream: stream, release: func() { released++ }}
			w := &streamWriterProbe{ResponseRecorder: httptest.NewRecorder(), failFlush: tc.failFlush, short: tc.short}
			if err := response.write(w); err != nil || released != 1 || w.writes != tc.wantWrites || w.flushes != tc.flushes {
				t.Fatalf("writes %d, flushes %d, releases %d, error %v", w.writes, w.flushes, released, err)
			}
			if tc.failFlush == 1 && policy.checks != 1 {
				t.Fatal("continued polling after header flush failed")
			}
			if tc.failFlush == 0 && !tc.short {
				checkStreamDeadlines(t, w)
			}
		})
	}
}

func checkStreamDeadlines(t *testing.T, w *streamWriterProbe) {
	t.Helper()
	if len(w.deadlines) != 2*w.flushes {
		t.Fatalf("write deadlines missing: %v", w.deadlines)
	}
	for i := range w.flushes {
		if w.deadlines[2*i].IsZero() || !w.deadlines[2*i+1].IsZero() {
			t.Fatalf("flush %d left an idle deadline: %v", i, w.deadlines)
		}
	}
}
