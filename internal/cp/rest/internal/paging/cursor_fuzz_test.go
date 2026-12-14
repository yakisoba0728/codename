package paging

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

var fuzzNow = time.Unix(10_000, 0).UTC()

func fuzzBinding(tb testing.TB) Binding {
	tb.Helper()
	subject, err := model.NewSubject(ports.SubjectID{1}, model.SubjectHuman)
	if err != nil {
		tb.Fatal(err)
	}
	scope, err := model.NewTenantScope(subject, work.ScopeProject, model.ScopeRef{
		InstallationID: work.ID{2}, OrganizationID: work.ID{3}, ProjectID: work.ID{4}})
	if err != nil {
		tb.Fatal(err)
	}
	return Binding{Key: work.Digest{5}, Domain: "fixture/", Action: "list", Scope: scope, Target: work.ID{6}}
}

func FuzzCursorDecode(f *testing.F) {
	binding := fuzzBinding(f)
	id := work.ID{7}
	valid := *binding.Encode(fuzzNow, fuzzNow.Add(-time.Second), id)
	for _, seed := range []string{
		"", "=", "!!", valid, valid + "=", valid[:len(valid)-1], string(make([]byte, 1<<12)),
		*binding.Encode(fuzzNow.Add(-15*time.Minute+time.Microsecond), fuzzNow.Add(-time.Hour), id),
		*binding.Encode(fuzzNow.Add(-15*time.Minute), fuzzNow.Add(-time.Hour), id),
		*binding.Encode(fuzzNow.Add(time.Microsecond), fuzzNow, id),
		*binding.Encode(fuzzNow, fuzzNow, work.ID{}),
		*binding.Encode(time.UnixMicro(math.MinInt64), time.UnixMicro(math.MinInt64), id),
	} {
		f.Add(seed)
		for i := range valid {
			flipped := []byte(valid)
			flipped[i] ^= 1
			f.Add(string(flipped))
		}
	}
	f.Fuzz(func(t *testing.T, token string) {
		asOf, before, id, err := binding.Decode(fuzzNow, token)
		if err != nil {
			if !errors.Is(err, errcode.REQ001) {
				t.Fatalf("undocumented error: %v", err)
			}
			if !asOf.IsZero() || !before.IsZero() || id != (work.ID{}) {
				t.Fatalf("error returned position: %v, %v, %x", asOf, before, id)
			}
			return
		}
		if asOf.After(fuzzNow) || fuzzNow.Sub(asOf) >= 15*time.Minute || before.After(asOf) || id == (work.ID{}) {
			t.Fatalf("accepted out-of-bounds position: %v, %v, %x", asOf, before, id)
		}
		if again := *binding.Encode(asOf, before, id); again != token {
			t.Fatalf("accepted non-canonical token %q, canonical form %q", token, again)
		}
	})
}

func FuzzCursorRoundTrip(f *testing.F) {
	nowMicro := fuzzNow.UnixMicro()
	window := (15 * time.Minute).Microseconds()
	f.Add(nowMicro, nowMicro, []byte{1})
	f.Add(nowMicro-window+1, nowMicro-window, []byte{1})
	f.Add(nowMicro-window, nowMicro-window, []byte{1})
	f.Add(nowMicro+1, nowMicro, []byte{1})
	f.Add(nowMicro, nowMicro+1, []byte{1})
	f.Add(nowMicro, nowMicro, []byte{})
	f.Add(int64(math.MinInt64), int64(math.MinInt64), []byte{1})
	f.Add(int64(math.MaxInt64), int64(math.MaxInt64), []byte{1})
	f.Fuzz(func(t *testing.T, asOfMicro, createdMicro int64, rawID []byte) {
		var id work.ID
		copy(id[:], rawID)
		binding := fuzzBinding(t)
		token := *binding.Encode(time.UnixMicro(asOfMicro), time.UnixMicro(createdMicro), id)
		asOf, before, gotID, err := binding.Decode(fuzzNow, token)
		wantOK := asOfMicro > nowMicro-window && asOfMicro <= nowMicro && createdMicro <= asOfMicro && id != (work.ID{})
		if (err == nil) != wantOK {
			t.Fatalf("decode error = %v, want accepted = %t", err, wantOK)
		}
		if err == nil && (asOf.UnixMicro() != asOfMicro || before.UnixMicro() != createdMicro || gotID != id) {
			t.Fatalf("round trip = %d, %d, %x; want %d, %d, %x", asOf.UnixMicro(), before.UnixMicro(), gotID, asOfMicro, createdMicro, id)
		}
		if err != nil && !errors.Is(err, errcode.REQ001) {
			t.Fatalf("undocumented error: %v", err)
		}
		other := binding
		other.Action = "otherList"
		if _, _, _, err := other.Decode(fuzzNow, token); err == nil {
			t.Fatal("cursor accepted by another action")
		}
		other = binding
		other.Target[0]++
		if _, _, _, err := other.Decode(fuzzNow, token); err == nil {
			t.Fatal("cursor accepted for another target")
		}
	})
}
