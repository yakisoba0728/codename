package rest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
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

func TestLogPageCursorSurvivesDeadlineAndGapLimit(t *testing.T) {
	scope := model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}, ProjectID: work.ID{3}, EnvironmentID: work.ID{4}}
	subject, err := model.NewSubject(model.SubjectID{5}, model.SubjectAutomation)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := model.NewTenantScope(subject, work.ScopeEnvironment, scope)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := observability.NewService(gapHistory{time.Now().Add(-time.Second)}, new(logPagePolicy), clock.Real{}, [32]byte{1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := observability.Request{Tenant: tenant, AccessID: work.ID{6}, Target: observability.Target{Scope: scope, Application: work.ID{7}}}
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
	middle := read(t.Context())
	if !middle.Truncated || middle.Gaps == nil || len(*middle.Gaps) != 64 {
		t.Fatal("gap-limited page did not return all 64 gaps")
	}
	last := read(t.Context())
	if last.Truncated || last.Gaps != nil || len(last.Items) != 1 || last.Items[0].Entry.Text != "after gap" {
		t.Fatal("gap pagination skipped or repeated data")
	}
}
