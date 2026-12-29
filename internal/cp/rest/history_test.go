package rest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type historyStore struct {
	IdentityBackend
	ports.HierarchyReader
	orgs, authorized []work.ID
	read             func(ports.HistoryQuery) []ports.HistoryRecord
}

func (h *historyStore) MemberOrganizations(context.Context, ports.Principal) ([]work.ID, error) {
	return h.orgs, nil
}

func (h *historyStore) AuthorizeOrganization(_ context.Context, org work.ID, _ model.SubjectID) error {
	h.authorized = append(h.authorized, org)
	return nil
}

func (h *historyStore) ReadHistory(_ context.Context, q ports.HistoryQuery) ([]ports.HistoryRecord, error) {
	return h.read(q), nil
}

func historyServer(t *testing.T, store *historyStore) (*strictServer, context.Context) {
	t.Helper()
	principal, err := model.NewSubject(model.SubjectID{1}, model.SubjectHuman)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), hierarchyCredentialKey{}, identity.AuthenticatedToken{Principal: principal})
	return &strictServer{deps: Dependencies{
		History: store, Hierarchy: store, Identity: &IdentityHandlers{backend: store},
		HierarchyInstallation: work.ID{9}, HierarchyCursorKey: work.Digest{1},
	}}, ctx
}

func TestHistoryRejectsInvalidFilters(t *testing.T) {
	s, ctx := historyServer(t, &historyStore{})
	zero := new(server.UID)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	outsideUTC := time.Date(9999, 12, 31, 23, 0, 0, 0, time.FixedZone("west", -2*60*60))
	for _, p := range []server.ListOperationsParams{
		{OrganizationRef: zero}, {ProjectRef: zero}, {EnvironmentRef: zero},
		{ApplicationRef: zero}, {TargetRef: zero}, {From: new(time.Time)}, {Until: new(time.Time)},
		{From: &at, Until: &at}, {From: &at, Until: new(at.Add(-time.Nanosecond))}, {Until: &outsideUTC},
		{ProjectRef: &server.UID{2}}, {OrganizationRef: &server.UID{1}, EnvironmentRef: &server.UID{3}},
	} {
		if _, err := s.listOperations(ctx, server.ListOperationsRequestObject{Params: p}); !errors.Is(err, errcode.REQ001) {
			t.Errorf("operations %+v: %v", p, err)
		}
		events := server.ListEventsParams{
			OrganizationRef: p.OrganizationRef, ProjectRef: p.ProjectRef, EnvironmentRef: p.EnvironmentRef,
			ApplicationRef: p.ApplicationRef, TargetRef: p.TargetRef, From: p.From, Until: p.Until,
		}
		if _, err := s.listEvents(ctx, server.ListEventsRequestObject{Params: events}); !errors.Is(err, errcode.REQ001) {
			t.Errorf("events %+v: %v", events, err)
		}
	}
}

func TestExplicitZeroIDCannotTurnIntoAListOrClearAFilter(t *testing.T) {
	store := &historyStore{orgs: []work.ID{{1}}}
	s, ctx := historyServer(t, store)
	check := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, errcode.REQ001) {
			t.Errorf("%s accepted a zero identifier: %v", name, err)
		}
	}
	_, err := s.listTokens(ctx, server.ListTokensRequestObject{})
	check("listTokens", err)
	_, err = s.listProject(ctx, server.ListProjectRequestObject{})
	check("listProject", err)
	_, err = s.getProject(ctx, server.GetProjectRequestObject{OrgId: server.UID{1}})
	check("getProject", err)
	zero := new(server.UID)
	for _, filters := range []fleetRead{{application: zero}, {group: zero}, {target: zero}} {
		_, err := fleetQuery(ctx, &Fleet{}, "listAssignment", filters)
		check("listAssignment", err)
	}
	for _, params := range []server.ListRouteParams{{ApplicationRef: zero}, {GroupRef: zero}} {
		_, err := s.listRoute(ctx, server.ListRouteRequestObject{Params: params})
		check("listRoute", err)
	}
	if len(store.authorized) != 0 {
		t.Fatal("a zero identifier triggered an organization lookup")
	}
}

func TestOperationCursorBindsEffectiveFilters(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	store := &historyStore{}
	s, ctx := historyServer(t, store)
	store.read = func(q ports.HistoryQuery) []ports.HistoryRecord {
		if q.Kind != "operations" || q.Scope.OrganizationID != (work.ID{1}) || q.Target != (work.ID{2}) ||
			q.Scope.ProjectID != (work.ID{3}) || q.Scope.EnvironmentID != (work.ID{4}) || q.Application != (work.ID{5}) ||
			!slices.Equal(q.Phases, []string{"Failed", "Queued"}) || !q.From.Equal(at) || q.Limit != 2 {
			t.Fatalf("unexpected query %+v", q)
		}
		if q.Before.IsZero() {
			return []ports.HistoryRecord{{At: at, ID: work.ID{4}}, {At: at, ID: work.ID{3}}}
		}
		if !q.Before.Equal(at) || q.BeforeID != (work.ID{4}) || q.BeforeOrg != q.Scope.OrganizationID {
			t.Fatalf("wrong cursor %+v", q)
		}
		return []ports.HistoryRecord{{At: at, ID: work.ID{3}}}
	}
	phases := []string{"Queued", "Failed", "Queued"}
	req := server.ListOperationsRequestObject{Params: server.ListOperationsParams{
		OrganizationRef: &server.UID{1}, TargetRef: &server.UID{2}, PageSize: new(1),
		ProjectRef: &server.UID{3}, EnvironmentRef: &server.UID{4}, ApplicationRef: &server.UID{5},
		Phase: &phases, From: new(at.In(time.FixedZone("KST", 9*60*60))),
	}}
	resp, err := s.listOperations(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Params.PageToken = resp.(server.ListOperations200JSONResponse).NextPageToken
	if req.Params.PageToken == nil || !slices.Equal(phases, []string{"Queued", "Failed", "Queued"}) {
		t.Fatal("missing cursor or mutated request phases")
	}
	req.Params.Phase, req.Params.From = &[]string{"Failed", "Queued"}, &at
	if _, err := s.listOperations(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Params.Phase = &[]string{"Queued"}
	if _, err := s.listOperations(ctx, req); !errors.Is(err, errcode.REQ002) {
		t.Fatalf("changed phase set: %v", err)
	}
}

func TestEventHistoryPaginatesAcrossOrganizationTies(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	low, high := work.ID{1}, work.ID{2}
	store := &historyStore{orgs: []work.ID{low, high}}
	s, ctx := historyServer(t, store)
	const kind = "example.codename.operation.queued"
	event := func(id byte, when time.Time, source string) ports.HistoryRecord {
		return ports.HistoryRecord{At: when, ID: work.ID{id}, Kind: kind, Source: source, Payload: []byte("{}")}
	}
	rows := map[work.ID][]ports.HistoryRecord{
		low:  {event(5, at, "first"), event(4, at, "low")},
		high: {event(4, at, "high"), event(9, at.Add(-time.Microsecond), "last")},
	}
	store.read = func(q ports.HistoryQuery) []ports.HistoryRecord {
		if q.Kind != "events" || q.Filter != kind || q.Limit != 3 {
			t.Fatalf("unexpected query %+v", q)
		}
		orgRows := rows[q.Scope.OrganizationID]
		if q.Before.IsZero() {
			return orgRows
		}
		if !q.Before.Equal(at) || q.BeforeID != (work.ID{4}) || q.BeforeOrg != high {
			t.Fatalf("wrong cursor %+v", q)
		}
		return orgRows[1:]
	}
	req := server.ListEventsRequestObject{Params: server.ListEventsParams{PageSize: new(2), Type: new(kind)}}
	for i, want := range [][2]string{{"first", "high"}, {"low", "last"}} {
		resp, err := s.listEvents(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		page := resp.(server.ListEvents200JSONResponse)
		if len(page.Items) != 2 || page.Items[0].Source != want[0] || page.Items[1].Source != want[1] ||
			(page.NextPageToken != nil) != (i == 0) {
			t.Fatalf("page %d: %+v", i, page)
		}
		req.Params.PageToken = page.NextPageToken
	}
	if !slices.Equal(store.authorized, []work.ID{low, high, low, high}) {
		t.Fatalf("authorized organizations %v", store.authorized)
	}
}

func TestEventHistoryKeepsTiesAtMovingPageBound(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	event := func(age int, id byte, source string) ports.HistoryRecord {
		return ports.HistoryRecord{At: at.Add(-time.Duration(age) * time.Second), ID: work.ID{id}, Source: source, Payload: []byte("{}")}
	}
	store := &historyStore{orgs: []work.ID{{1}, {2}, {3}}}
	s, ctx := historyServer(t, store)
	byOrg := map[byte][]ports.HistoryRecord{
		1: {event(0, 8, "1a"), event(1, 7, "1b"), event(2, 5, "1c"), event(4, 2, "1d")},
		2: {event(1, 7, "2a"), event(1, 6, "2b"), event(2, 5, "2c")},
		3: {event(1, 7, "3a"), event(1, 4, "3b"), event(5, 2, "3c")},
	}
	store.read = func(q ports.HistoryQuery) []ports.HistoryRecord {
		org := q.Scope.OrganizationID[0]
		if q.Before.IsZero() {
			want := []time.Time{{}, {}, at.Add(-2 * time.Second), at.Add(-time.Second)}
			if !q.From.Equal(want[org]) {
				t.Fatalf("organization %d lower bound = %v, want %v", org, q.From, want[org])
			}
		}
		return filteredEventRows(byOrg[org], q)
	}
	req := server.ListEventsRequestObject{Params: server.ListEventsParams{PageSize: new(2)}}
	want := []string{"1a", "3a", "2a", "1b", "2b", "3b", "2c", "1c", "1d", "3c"}
	for i := 0; i < len(want); i += 2 {
		response, err := s.listEvents(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		page := response.(server.ListEvents200JSONResponse)
		if len(page.Items) != 2 || page.Items[0].Source != want[i] || page.Items[1].Source != want[i+1] ||
			(page.NextPageToken != nil) != (i+2 < len(want)) {
			t.Fatalf("offset %d: got %+v, want %v", i, page, want[i:i+2])
		}
		req.Params.PageToken = page.NextPageToken
	}
}

func filteredEventRows(records []ports.HistoryRecord, q ports.HistoryQuery) []ports.HistoryRecord {
	var rows []ports.HistoryRecord
	for _, row := range records {
		if row.At.Before(q.From) || !q.Before.IsZero() && row.At.After(q.Before) {
			continue
		}
		if row.At.Equal(q.Before) && (row.ID[0] > q.BeforeID[0] || row.ID == q.BeforeID && q.Scope.OrganizationID[0] >= q.BeforeOrg[0]) {
			continue
		}
		rows = append(rows, row)
	}
	return rows[:min(len(rows), int(q.Limit))]
}

func TestHistoryCancellationDiscardsPartialPage(t *testing.T) {
	store := &historyStore{orgs: []work.ID{{1}, {2}}}
	s, parent := historyServer(t, store)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	store.read = func(q ports.HistoryQuery) []ports.HistoryRecord {
		cancel()
		return []ports.HistoryRecord{{At: time.Now(), ID: work.ID{1}, Payload: []byte("{}")}}
	}
	page, err := s.listEvents(ctx, server.ListEventsRequestObject{})
	if !errors.Is(err, context.Canceled) || page != nil || len(store.authorized) != 1 {
		t.Fatalf("cancelled read returned %v, %v after authorizing %v", page, err, store.authorized)
	}
}

func TestAuditHistoryBindsTheSameInstantAcrossTimeZones(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	store := &historyStore{}
	s, ctx := historyServer(t, store)
	org := server.UID{1}
	for _, req := range []server.ListAuditRequestObject{
		{}, {OrgId: org, Params: server.ListAuditParams{From: new(time.Time)}},
		{OrgId: org, Params: server.ListAuditParams{Until: new(time.Time)}},
	} {
		if _, err := s.listAudit(ctx, req); !errors.Is(err, errcode.REQ001) {
			t.Fatalf("audit %+v: %v", req, err)
		}
	}
	store.read = func(q ports.HistoryQuery) []ports.HistoryRecord {
		if q.Kind != "audit" || q.Scope.OrganizationID != (work.ID{1}) || q.Filter != "deploy" ||
			q.From != at || q.Until != at.Add(time.Second) {
			t.Fatalf("unexpected audit query %+v", q)
		}
		if q.Before.IsZero() {
			return []ports.HistoryRecord{{At: at, ID: work.ID{2}}, {At: at, ID: work.ID{1}}}
		}
		if !q.Before.Equal(at) || q.BeforeID != (work.ID{2}) {
			t.Fatalf("wrong audit cursor %+v", q)
		}
		return []ports.HistoryRecord{{At: at, ID: work.ID{1}}}
	}
	zone := time.FixedZone("KST", 9*60*60)
	req := server.ListAuditRequestObject{OrgId: org, Params: server.ListAuditParams{
		PageSize: new(1), Action: new("deploy"), From: new(at.In(zone)), Until: new(at.Add(time.Second).In(zone)),
	}}
	response, err := s.listAudit(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Params.PageToken = response.(server.ListAudit200JSONResponse).NextPageToken
	if req.Params.PageToken == nil {
		t.Fatal("missing audit cursor")
	}
	req.Params.From, req.Params.Until = &at, new(at.Add(time.Second))
	if _, err := s.listAudit(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Params.Until = new(at.Add(2 * time.Second))
	if _, err := s.listAudit(ctx, req); !errors.Is(err, errcode.REQ002) {
		t.Fatalf("changed audit time range: %v", err)
	}
}
