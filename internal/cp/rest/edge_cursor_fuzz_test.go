package rest

import (
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

var edgeFuzzNow = time.Unix(10_000, 0).UTC()

func edgeFuzzScope(tb testing.TB, kind work.ScopeKind, subject byte, ref model.ScopeRef) ports.TenantScope {
	tb.Helper()
	actor, err := model.NewSubject(ports.SubjectID{subject}, model.SubjectHuman)
	if err != nil {
		tb.Fatal(err)
	}
	scope, err := model.NewTenantScope(actor, kind, ref)
	if err != nil {
		tb.Fatal(err)
	}
	return scope
}

func edgeFuzzRef() model.ScopeRef {
	return model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}, ProjectID: work.ID{3}, EnvironmentID: work.ID{4}}
}

func fuzzScopeRefMutations() map[string]func(*model.ScopeRef) {
	return map[string]func(*model.ScopeRef){
		"installation": func(r *model.ScopeRef) { r.InstallationID[0]++ },
		"organization": func(r *model.ScopeRef) { r.OrganizationID[0]++ },
		"project":      func(r *model.ScopeRef) { r.ProjectID[0]++ },
		"environment":  func(r *model.ScopeRef) { r.EnvironmentID[0]++ },
	}
}

func edgeFuzzQuery(tb testing.TB) ports.EdgeQuery {
	return ports.EdgeQuery{
		Scope: edgeFuzzScope(tb, work.ScopeEnvironment, 5, edgeFuzzRef()), Application: work.ID{6}, Group: work.ID{7},
		Service: new("web"), AsOf: edgeFuzzNow,
	}
}

func FuzzEdgeCursor(f *testing.F) {
	service := &EdgeServices{CursorKey: work.Digest{8}}
	query := edgeFuzzQuery(f)
	valid := *service.encodeCursor("listRoute", query, work.ID{9}, edgeFuzzNow.Add(-time.Second))
	for _, seed := range []string{
		"", "=", "!!", valid, valid + "=", valid[:len(valid)-1], string(make([]byte, 1<<12)),
		*service.encodeCursor("listRoute", query, work.ID{}, edgeFuzzNow),
		*service.encodeCursor("listRoute", query, work.ID{9}, edgeFuzzNow.Add(time.Second)),
	} {
		f.Add(seed)
		for i := range valid {
			flipped := []byte(valid)
			flipped[i] ^= 1
			f.Add(string(flipped))
		}
	}
	f.Fuzz(func(t *testing.T, token string) {
		decoded := query
		if err := service.decodeCursor("listRoute", &decoded, token); err != nil {
			if !errors.Is(err, errcode.REQ001) {
				t.Fatalf("undocumented error: %v", err)
			}
			if decoded.AsOf != query.AsOf || decoded.Before != (work.ID{}) || !decoded.BeforeTime.IsZero() {
				t.Fatalf("rejected cursor changed the query: %+v", decoded)
			}
			return
		}
		if decoded.AsOf.After(query.AsOf) || query.AsOf.Sub(decoded.AsOf) >= 15*time.Minute ||
			decoded.BeforeTime.After(decoded.AsOf) || decoded.Before == (work.ID{}) {
			t.Fatalf("accepted out-of-bounds position: %+v", decoded)
		}
		if again := *service.encodeCursor("listRoute", decoded, decoded.Before, decoded.BeforeTime); again != token {
			t.Fatalf("accepted non-canonical token %q, canonical form %q", token, again)
		}
	})
}

func FuzzEdgeCursorBinding(f *testing.F) {
	f.Add([]byte{9}, int64(0), int64(0), "web")
	f.Add([]byte{9}, int64(1), int64(1), "")
	f.Add([]byte{1, 2, 3}, int64(-1), int64(1<<40), "web2")
	f.Fuzz(func(t *testing.T, rawID []byte, asOfAge, createdAge int64, serviceName string) {
		var id work.ID
		copy(id[:], rawID)
		window := (15 * time.Minute).Microseconds()
		minted := edgeFuzzQuery(t)
		minted.Service = &serviceName
		minted.AsOf = edgeFuzzNow.Add(-time.Duration(uint64(asOfAge)%uint64(window)) * time.Microsecond)
		created := minted.AsOf.Add(-time.Duration(uint64(createdAge)%(1<<40)) * time.Microsecond)
		service := &EdgeServices{CursorKey: work.Digest{8}}
		token := *service.encodeCursor("listRoute", minted, id, created)

		query := edgeFuzzQuery(t)
		query.Service = &serviceName
		err := service.decodeCursor("listRoute", &query, token)
		if (err == nil) != (id != work.ID{}) {
			t.Fatalf("own cursor: error = %v, id = %x", err, id)
		}
		if err == nil && (!query.AsOf.Equal(minted.AsOf) || !query.BeforeTime.Equal(created) || query.Before != id) {
			t.Fatalf("round trip = %+v", query)
		}
		for name, other := range edgeCursorVariants(t, serviceName) {
			rejected := other.query
			if err := other.service.decodeCursor(other.action, &rejected, token); err == nil {
				t.Fatalf("%s: cursor accepted for a different binding", name)
			}
		}
	})
}

type edgeCursorBinding struct {
	service *EdgeServices
	action  model.Action
	query   ports.EdgeQuery
}

func edgeCursorVariants(tb testing.TB, serviceName string) map[string]edgeCursorBinding {
	tb.Helper()
	query := edgeFuzzQuery(tb)
	query.Service = &serviceName
	service := &EdgeServices{CursorKey: work.Digest{8}}
	variants := map[string]edgeCursorBinding{
		"action": {service, "listTunnel", query},
		"key":    {&EdgeServices{CursorKey: work.Digest{9}}, "listRoute", query},
	}
	add := func(name string, change func(*ports.EdgeQuery)) {
		other := query
		change(&other)
		variants[name] = edgeCursorBinding{service, "listRoute", other}
	}
	add("application", func(q *ports.EdgeQuery) { q.Application[0]++ })
	add("group", func(q *ports.EdgeQuery) { q.Group[0]++ })
	add("no service", func(q *ports.EdgeQuery) { q.Service = nil })
	add("service", func(q *ports.EdgeQuery) { q.Service = new(serviceName + "x") })
	add("subject", func(q *ports.EdgeQuery) { q.Scope = edgeFuzzScope(tb, work.ScopeEnvironment, 6, edgeFuzzRef()) })
	for name, mutate := range fuzzScopeRefMutations() {
		ref := edgeFuzzRef()
		mutate(&ref)
		add(name, func(q *ports.EdgeQuery) { q.Scope = edgeFuzzScope(tb, work.ScopeEnvironment, 5, ref) })
	}
	add("scope depth", func(q *ports.EdgeQuery) {
		ref := edgeFuzzRef()
		ref.EnvironmentID = work.ID{}
		q.Scope = edgeFuzzScope(tb, work.ScopeProject, 5, ref)
	})
	return variants
}
