package rest

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

var fleetFuzzNow = time.Unix(10_000, 0)

func fleetFuzzService(key byte, now time.Time) *Fleet {
	return &Fleet{CursorKey: work.Digest{key}, Now: func() time.Time { return now }}
}

func fleetFuzzScope(tb testing.TB, kind model.SubjectKind, subject byte, ref model.ScopeRef) ports.TenantScope {
	tb.Helper()
	actor, err := model.NewSubject(model.SubjectID{subject}, kind)
	if err != nil {
		tb.Fatal(err)
	}
	scope, err := model.NewTenantScope(actor, work.ScopeEnvironment, ref)
	if err != nil {
		tb.Fatal(err)
	}
	return scope
}

func fleetFuzzRef() model.ScopeRef {
	return model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}, ProjectID: work.ID{3}, EnvironmentID: work.ID{4}}
}

func fleetFuzzQuery(tb testing.TB, runtime, role string) ports.FleetQuery {
	return ports.FleetQuery{
		Scope: fleetFuzzScope(tb, model.SubjectHuman, 5, fleetFuzzRef()), Group: work.ID{6}, Target: work.ID{7},
		Runtime: runtime, Role: role,
	}
}

func FuzzFleetCursor(f *testing.F) {
	service := fleetFuzzService(8, fleetFuzzNow)
	query := fleetFuzzQuery(f, "docker", "edge")
	valid := service.encodeCursor("listServer", query, work.ID{9})
	for _, seed := range []string{
		"", "=", "!!", valid, valid + "=", valid[:len(valid)-1], string(make([]byte, 1<<12)),
		service.encodeCursor("listServer", query, work.ID{}),
		fleetFuzzService(8, fleetFuzzNow.Add(time.Second)).encodeCursor("listServer", query, work.ID{9}),
		fleetFuzzService(8, fleetFuzzNow.Add(-14*time.Minute)).encodeCursor("listServer", query, work.ID{9}),
		fleetFuzzService(8, fleetFuzzNow.Add(-15*time.Minute)).encodeCursor("listServer", query, work.ID{9}),
	} {
		f.Add(seed)
		for i := range valid {
			flipped := []byte(valid)
			flipped[i] ^= 1
			f.Add(string(flipped))
		}
	}
	f.Fuzz(func(t *testing.T, token string) {
		last, err := service.decodeCursor("listServer", query, token)
		if err != nil {
			if !errors.Is(err, errcode.REQ002) {
				t.Fatalf("undocumented error: %v", err)
			}
			if last != (work.ID{}) {
				t.Fatalf("rejected cursor returned position %x", last)
			}
			return
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
		if err != nil {
			t.Fatalf("accepted undecodable token %q: %v", token, err)
		}
		issued := time.Unix(int64(binary.BigEndian.Uint64(raw)), 0)
		if age := fleetFuzzNow.Sub(issued); age < 0 || age >= 15*time.Minute {
			t.Fatalf("accepted cursor of age %v", age)
		}
		if again := fleetFuzzService(8, issued).encodeCursor("listServer", query, last); again != token {
			t.Fatalf("accepted non-canonical token %q, canonical form %q", token, again)
		}
	})
}

func FuzzFleetCursorBinding(f *testing.F) {
	f.Add([]byte{9}, "docker", "edge", int64(0), uint8(1))
	f.Add([]byte{}, "", "", int64(1), uint8(0x80))
	f.Add([]byte{1, 2, 3}, "a", "\x00b", int64(-1), uint8(0xff))
	f.Add([]byte{1}, "a\x00", "b", int64(1<<40), uint8(2))
	f.Fuzz(func(t *testing.T, rawID []byte, runtime, role string, age int64, mask uint8) {
		var id work.ID
		copy(id[:], rawID)
		window := int64(15 * 60)
		minted := fleetFuzzNow.Add(-time.Duration(uint64(age)%uint64(window)) * time.Second)
		query := fleetFuzzQuery(t, runtime, role)
		token := fleetFuzzService(8, minted).encodeCursor("listServer", query, id)

		got, err := fleetFuzzService(8, fleetFuzzNow).decodeCursor("listServer", query, token)
		if err != nil || got != id {
			t.Fatalf("own cursor: id = %x, error = %v", got, err)
		}
		service := fleetFuzzService(8, fleetFuzzNow)
		for name, other := range fleetCursorVariants(t, runtime, role) {
			if _, err := other.service.decodeCursor(other.action, other.query, token); err == nil {
				t.Fatalf("%s: cursor accepted for a different binding", name)
			}
		}
		if mask == 0 {
			mask = 1
		}
		fleetFuzzRejectTampering(t, service, query, token, mask)
		for _, age := range []time.Duration{-time.Second, 15 * time.Minute} {
			expired := fleetFuzzService(8, minted.Add(age))
			if _, err := expired.decodeCursor("listServer", query, token); !errors.Is(err, errcode.REQ002) {
				t.Fatalf("clock offset %v: cursor accepted: %v", age, err)
			}
		}
	})
}

func fleetFuzzRejectTampering(t *testing.T, service *Fleet, query ports.FleetQuery, token string, mask uint8) {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	for i := range raw {
		raw[i] ^= mask
		tampered := base64.RawURLEncoding.EncodeToString(raw)
		raw[i] ^= mask
		if _, err := service.decodeCursor("listServer", query, tampered); !errors.Is(err, errcode.REQ002) {
			t.Fatalf("byte %d xor %#x accepted: %v", i, mask, err)
		}
	}
}

type fleetCursorBinding struct {
	service *Fleet
	action  model.Action
	query   ports.FleetQuery
}

func fleetCursorVariants(tb testing.TB, runtime, role string) map[string]fleetCursorBinding {
	tb.Helper()
	service := fleetFuzzService(8, fleetFuzzNow)
	query := fleetFuzzQuery(tb, runtime, role)
	variants := map[string]fleetCursorBinding{
		"action": {service, "listAgent", query},
		"key":    {fleetFuzzService(9, fleetFuzzNow), "listServer", query},
	}
	add := func(name string, change func(*ports.FleetQuery)) {
		other := query
		change(&other)
		variants[name] = fleetCursorBinding{service, "listServer", other}
	}
	add("group", func(q *ports.FleetQuery) { q.Group[0]++ })
	add("target", func(q *ports.FleetQuery) { q.Target[0]++ })
	add("runtime", func(q *ports.FleetQuery) { q.Runtime += "x" })
	add("role", func(q *ports.FleetQuery) { q.Role += "x" })
	add("no runtime", func(q *ports.FleetQuery) {
		if q.Runtime == "" {
			q.Runtime = "x"
		} else {
			q.Runtime = ""
		}
	})
	add("no role", func(q *ports.FleetQuery) {
		if q.Role == "" {
			q.Role = "x"
		} else {
			q.Role = ""
		}
	})
	add("subject", func(q *ports.FleetQuery) { q.Scope = fleetFuzzScope(tb, model.SubjectHuman, 6, fleetFuzzRef()) })
	add("subject kind", func(q *ports.FleetQuery) { q.Scope = fleetFuzzScope(tb, model.SubjectAutomation, 5, fleetFuzzRef()) })
	for name, mutate := range fuzzScopeRefMutations() {
		ref := fleetFuzzRef()
		mutate(&ref)
		add(name, func(q *ports.FleetQuery) { q.Scope = fleetFuzzScope(tb, model.SubjectHuman, 5, ref) })
	}
	return variants
}
