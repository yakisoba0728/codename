package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/cp/rest/internal/representation"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type historyItem struct {
	ports.HistoryRecord
	org work.ID
}

// ReadHistory returns each organization's rows in descending cursor order.
// Merge only the page and its lookahead, reusing the previous page as scratch.
type historyWindow struct {
	items, scratch []historyItem
}

func historyBefore(row *ports.HistoryRecord, org work.ID, other *historyItem) bool {
	if order := row.At.Compare(other.At); order != 0 {
		return order > 0
	}
	if order := bytes.Compare(row.ID[:], other.ID[:]); order != 0 {
		return order > 0
	}
	if order := bytes.Compare(org[:], other.org[:]); order != 0 {
		return order > 0
	}
	return row.Kind > other.Kind
}

func (w *historyWindow) merge(org work.ID, rows []ports.HistoryRecord, limit int) {
	if len(rows) == 0 || len(w.items) == limit && !historyBefore(&rows[0], org, &w.items[limit-1]) {
		return
	}
	count := min(limit, len(w.items)+len(rows))
	merged := slices.Grow(w.scratch, count)
	i := 0
	for len(merged) < count {
		if len(rows) > 0 && (i == len(w.items) || historyBefore(&rows[0], org, &w.items[i])) {
			merged = append(merged, historyItem{HistoryRecord: rows[0], org: org})
			rows = rows[1:]
		} else {
			merged = append(merged, w.items[i])
			i++
		}
	}
	clear(w.items)
	w.items, w.scratch = merged, w.items[:0]
}

func (s *strictServer) history(ctx context.Context, action model.Action, query ports.HistoryQuery,
	size *int, token *string) ([]historyItem, *string, error) {
	if s.deps.History == nil {
		return nil, nil, errcode.PLATFORM001
	}
	if query.ScopeFilter == "installation" {
		return nil, nil, errcode.RES001
	}
	credential := hierarchyCredential(ctx)
	scopeErr := narrowHistoryScope(&query, credential.Scope, credential.Application)
	ports.ObserveAuditOrganization(ctx, query.Scope.OrganizationID)
	if !query.From.IsZero() && !query.Until.IsZero() && !query.From.Before(query.Until) {
		return nil, nil, errcode.REQ001
	}
	if scopeErr != nil {
		return nil, nil, scopeErr
	}
	page, err := s.page(ctx, string(action), query, size, token)
	if err != nil {
		return nil, nil, err
	}
	query.Before, query.BeforeID, query.BeforeOrg, query.BeforeKind = page.after.At, page.after.ID, page.after.Organization, page.after.Kind
	query.Limit = page.limit + 1
	items, err := s.readHistoryPage(ctx, action, query)
	if err != nil || len(items) <= int(page.limit) {
		return items, nil, err
	}
	last := &items[page.limit-1]
	return items[:page.limit], s.nextPage(page, pagePosition{ID: last.ID, Organization: last.org, At: last.At, Kind: last.Kind}), nil
}

func (s *strictServer) readHistoryPage(ctx context.Context, action model.Action, query ports.HistoryQuery) ([]historyItem, error) {
	orgs := []work.ID{query.Scope.OrganizationID}
	if orgs[0] == (work.ID{}) {
		var err error
		orgs, err = s.memberOrganizations(ctx)
		if err != nil {
			return nil, err
		}
	}
	var window historyWindow
	for _, org := range orgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		query.Scope.OrganizationID = org
		if err := s.authorizeRead(ctx, action, query.Scope, query.Application); err != nil {
			return nil, err
		}
		rows, err := s.deps.History.ReadHistory(ctx, query)
		if err != nil {
			return nil, err
		}
		window.merge(org, rows, int(query.Limit))
		if len(window.items) == int(query.Limit) {
			// Older rows cannot reach this page. Keep the bound inclusive so
			// another organization's rows at the same instant still compete.
			query.From = window.items[query.Limit-1].At
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return window.items, nil
}

func narrowHistoryScope(query *ports.HistoryQuery, grant model.ScopeRef, app work.ID) error {
	for _, pair := range []struct {
		requested *work.ID
		granted   work.ID
	}{
		{&query.Scope.OrganizationID, grant.OrganizationID}, {&query.Scope.ProjectID, grant.ProjectID},
		{&query.Scope.EnvironmentID, grant.EnvironmentID}, {&query.Application, app},
	} {
		if *pair.requested == (work.ID{}) {
			*pair.requested = pair.granted
		} else if pair.granted != (work.ID{}) && *pair.requested != pair.granted {
			return errcode.RES001
		}
	}
	ref := query.Scope
	if (ref.EnvironmentID != (work.ID{}) && ref.ProjectID == (work.ID{})) ||
		(ref.ProjectID != (work.ID{}) && ref.OrganizationID == (work.ID{})) {
		return errcode.REQ001
	}
	return nil
}

func (s *strictServer) listTokens(ctx context.Context, req server.ListTokensRequestObject) (server.ListTokensResponseObject, error) {
	if req.OrgId == (server.UID{}) {
		return nil, errcode.REQ001
	}
	p := req.Params
	ref := s.hierarchyRef(req.OrgId, server.UID{}, server.UID{})
	rows, next, err := s.history(ctx, "listTokens", ports.HistoryQuery{Scope: ref, Kind: "tokens", Filter: string(deref(p.Kind))}, p.PageSize, p.PageToken)
	if err != nil {
		return nil, err
	}
	items := make([]server.TokenMetadata, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		item := server.TokenMetadata{Uid: server.UID(row.ID), Kind: server.TokenMetadataKind(row.Kind), ExpiresAt: row.At,
			ProjectRef: optionalUID(row.Project), EnvironmentRef: optionalUID(row.Environment)}
		if !row.RevokedAt.IsZero() {
			item.RevokedAt = new(row.RevokedAt)
		}
		if len(row.Scopes) > 0 {
			scopes := make([]server.Scope, 0, len(row.Scopes))
			for _, scope := range row.Scopes {
				scopes = append(scopes, server.Scope(scope))
			}
			item.Scopes = &scopes
		}
		items = append(items, item)
	}
	return server.ListTokens200JSONResponse{Items: items, NextPageToken: next}, nil
}

func (s *strictServer) listAudit(ctx context.Context, req server.ListAuditRequestObject) (server.ListAuditResponseObject, error) {
	p := req.Params
	query, err := s.historyFilters(&req.OrgId, nil, nil, nil, nil, p.From, p.Until)
	if err != nil {
		return nil, err
	}
	query.Kind, query.Filter = "audit", deref(p.Action)
	rows, next, err := s.history(ctx, "listAudit", query, p.PageSize, p.PageToken)
	if err != nil {
		return nil, err
	}
	items := make([]server.AuditEntry, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		item := server.AuditEntry{Uid: server.UID(row.ID), At: row.At, Action: row.Action,
			Result: server.AuditEntryResult(row.Result), ActorRef: optionalUID(row.Actor), RequestId: server.UID(row.Request), PlanRef: optionalUID(row.Plan)}
		var fields struct {
			Code    *string
			PathIDs *map[string]string
			Count   *int64
		}
		if len(row.Payload) != 0 {
			if err := json.Unmarshal(row.Payload, &fields); err != nil {
				return nil, err
			}
		}
		item.Code, item.PathIds, item.Count = fields.Code, fields.PathIDs, fields.Count
		items = append(items, item)
	}
	return server.ListAudit200JSONResponse{Items: items, NextPageToken: next}, nil
}

// Readers use zero values to mean an omitted filter. Reject explicit zeros
// before they can turn a scoped request into a wider query.
func hasZeroRef(refs ...*server.UID) bool {
	for _, ref := range refs {
		if ref != nil && *ref == (server.UID{}) {
			return true
		}
	}
	return false
}

func validTimeFilters(from, until *time.Time) bool {
	for _, bound := range []*time.Time{from, until} {
		if bound != nil && (bound.IsZero() || bound.UTC().Year() < 1 || bound.UTC().Year() > 9999) {
			return false
		}
	}
	return true
}

func (s *strictServer) historyFilters(org, project, env, app, target *server.UID, from, until *time.Time) (ports.HistoryQuery, error) {
	if hasZeroRef(org, project, env, app, target) || !validTimeFilters(from, until) {
		return ports.HistoryQuery{}, errcode.REQ001
	}
	return ports.HistoryQuery{
		Scope:       s.hierarchyRef(deref(org), deref(project), deref(env)),
		Application: uidValue(app), Target: uidValue(target),
		From: deref(from).UTC(), Until: deref(until).UTC(),
	}, nil
}

func (s *strictServer) listOperations(ctx context.Context, req server.ListOperationsRequestObject) (server.ListOperationsResponseObject, error) {
	p := req.Params
	query, err := s.historyFilters(p.OrganizationRef, p.ProjectRef, p.EnvironmentRef, p.ApplicationRef, p.TargetRef, p.From, p.Until)
	if err != nil {
		return nil, err
	}
	query.Kind, query.ScopeFilter = "operations", string(deref(p.Scope))
	// SQL matches any requested phase. Bind the cursor to that set.
	phases := slices.Clone(deref(p.Phase))
	slices.Sort(phases)
	query.Phases = slices.Compact(phases)
	rows, next, err := s.history(ctx, "listOperations", query, p.PageSize, p.PageToken)
	if err != nil {
		return nil, err
	}
	items := make([]server.Operation, 0, len(rows))
	requestID := ports.RequestIDFromContext(ctx)
	for i := range rows {
		item, err := representation.ReleaseOperation(rows[i].Operation, requestID)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return server.ListOperations200JSONResponse{Items: items, NextPageToken: next}, nil
}

func (s *strictServer) listEvents(ctx context.Context, req server.ListEventsRequestObject) (server.ListEventsResponseObject, error) {
	p := req.Params
	query, err := s.historyFilters(p.OrganizationRef, p.ProjectRef, p.EnvironmentRef, p.ApplicationRef, p.TargetRef, p.From, p.Until)
	if err != nil {
		return nil, err
	}
	query.Kind, query.ScopeFilter, query.Filter = "events", string(deref(p.Scope)), deref(p.Type)
	rows, next, err := s.history(ctx, "listEvents", query, p.PageSize, p.PageToken)
	if err != nil {
		return nil, err
	}
	items := make([]server.CloudEvent, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		var data server.EventData
		if err := json.Unmarshal(row.Payload, &data); err != nil {
			return nil, errcode.New(errcode.PLATFORM001, err)
		}
		items = append(items, server.CloudEvent{Id: server.UID(row.ID), Specversion: "1.0", Time: row.At,
			Type: row.Kind, Source: row.Source, Data: data})
	}
	return server.ListEvents200JSONResponse{Items: items, NextPageToken: next}, nil
}

func deref[T any](p *T) T {
	if p != nil {
		return *p
	}
	var zero T
	return zero
}
