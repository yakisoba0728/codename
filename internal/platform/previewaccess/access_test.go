package previewaccess

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
)

type testKey ed25519.PrivateKey

func (k testKey) PublicKey() [32]byte {
	return [32]byte(ed25519.PrivateKey(k).Public().(ed25519.PublicKey))
}
func (k testKey) Sign(raw []byte) ([]byte, error) {
	return ed25519.Sign(ed25519.PrivateKey(k), raw), nil
}

func TestPreviewEvidence(t *testing.T) {
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := testKey(private)
	now := time.Now().UTC().Truncate(time.Microsecond)
	scope := Scope{Installation: work.ID{1}, Organization: work.ID{2}, Group: work.ID{3}, Agent: work.ID{4}, Enrollment: 1, Zone: "preview.example.test"}
	c := Candidate{Project: work.ID{5}, Environment: work.ID{6}, Application: work.ID{7}, Number: 17, Generation: 3, Head: strings.Repeat("a", 40), Host: "pr-17-web-preview." + scope.Zone, Expires: now.Add(8 * 24 * time.Hour).UnixMicro()}
	ticket := Ticket{Scope: scope, Candidate: c, Trust: 2, ID: work.ID{8}, Subject: work.ID{9}, Kind: Member, Issued: now.UnixMicro(), ExchangeBefore: now.Add(ExchangeTTL).UnixMicro(), Expires: now.Add(MemberTTL).UnixMicro()}
	route := Route{Candidate: c, Revision: work.ID{10}, Backend: netip.MustParseAddrPort("10.1.2.3:21000"), Until: c.Expires, Active: []work.ID{ticket.ID}}
	state := State{Scope: scope, Trust: ticket.Trust, Issued: ticket.Issued, Sequence: 2, Revoked: []work.ID{{11}}, Routes: []Route{route}}
	raw, err := SignTicket(ticket, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyTicket(raw, pub, now)
	if err != nil || got != ticket {
		t.Fatalf("ticket round trip: %v", err)
	}
	if _, err := VerifyTicket(raw, pub, now.Add(ExchangeTTL)); err == nil {
		t.Fatal("expired exchange")
	}
	if _, err := VerifyTicket(raw, pub, now.Add(-6*time.Second)); err == nil {
		t.Fatal("future ticket")
	}
	signed, err := SignState(state, key)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyState(signed, pub, now)
	if err != nil || verified.Floor() != state.Floor() {
		t.Fatalf("state round trip: %v", err)
	}
	if _, err := VerifyState(signed, pub, now.Add(StateTTL)); err == nil {
		t.Fatal("stale state")
	}
	if _, err := VerifyState(raw, pub, now); err == nil {
		t.Fatal("ticket authorized as state")
	}
	if _, err := VerifyTicket(signed, pub, now); err == nil {
		t.Fatal("state authorized as ticket")
	}
	for _, bad := range []string{raw + "=", raw + "\n", raw[1:], strings.Repeat("A", MaxTicket+1)} {
		if _, err := VerifyTicket(bad, pub, now); err == nil {
			t.Fatal("invalid encoding")
		}
	}
	checkInvalidGrants(t, key, ticket, state, now)
}

func checkInvalidGrants(t *testing.T, key testKey, ticket Ticket, state State, now time.Time) {
	t.Helper()
	scope := ticket.Scope
	for _, mutate := range []func(*Ticket){
		func(v *Ticket) { v.ExchangeBefore++ }, func(v *Ticket) { v.Expires++ }, func(v *Ticket) { v.Candidate.Expires = v.Expires - 1 },
		func(v *Ticket) { v.Candidate.Host = "pr-170-web-preview." + scope.Zone }, func(v *Ticket) { v.Candidate.Host = "pr-17-web.evil-preview." + scope.Zone },
		func(v *Ticket) { v.Candidate.Head = strings.Repeat("F", 40) }, func(v *Ticket) { v.Kind = Share }, func(v *Ticket) { v.Scope.Agent = work.ID{} },
	} {
		bad := ticket
		mutate(&bad)
		if _, err := SignTicket(bad, key); err == nil {
			t.Fatal("accepted invalid grant")
		}
	}
	for _, mutate := range []func(*Ticket){
		func(v *Ticket) { v.Scope.Enrollment++ }, func(v *Ticket) { v.Trust++ }, func(v *Ticket) { v.ID = work.ID{11} }, func(v *Ticket) { v.Candidate.Generation++ }, func(v *Ticket) { v.Candidate.Environment = work.ID{20} },
	} {
		bad := ticket
		mutate(&bad)
		if _, ok := state.Allows(bad, now); ok {
			t.Fatal("wrong security context")
		}
	}
	ticket.Kind = Share
	ticket.Subject = work.ID{}
	ticket.Expires = now.Add(ShareTTL).UnixMicro()
	ticket.ExchangeBefore = ticket.Expires
	if _, err := SignTicket(ticket, key); err != nil {
		t.Fatal(err)
	}
	ticket.Expires++
	ticket.ExchangeBefore++
	if _, err := SignTicket(ticket, key); err == nil {
		t.Fatal("share over seven days")
	}
	state.Revoked = []work.ID{ticket.ID}
	if _, err := SignState(state, key); err == nil {
		t.Fatal("revoked and active ticket")
	}
	state.Revoked = nil
	state.Routes[0].Backend = netip.MustParseAddrPort("127.0.0.1:80")
	if _, err := SignState(state, key); err == nil {
		t.Fatal("local backend")
	}
}
func TestPreviewFloor(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	s := State{Trust: 4, Sequence: 1, Issued: now.UnixMicro()}
	if !s.Deadline(now.Add(-time.Second)).Equal(now.Add(59*time.Second)) || !s.Deadline(now.Add(time.Second)).Equal(now.Add(time.Minute)) {
		t.Fatal("refresh extended deadline")
	}
	old := s.Floor()
	s.Issued++
	if err := s.Floor().Check(old); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(old.Check(s.Floor()), ErrStale) {
		t.Fatal("old allowlist")
	}
	s.Revoked = []work.ID{{1}}
	if !errors.Is(s.Floor().Check(old), ErrConflict) {
		t.Fatal("conflicting digest")
	}
	s.Sequence++
	if err := s.Floor().Check(old); err != nil {
		t.Fatal(err)
	}
	next := s.Floor()
	s.Trust++
	s.Sequence = 0
	if s.Floor().Check(next) != nil || !errors.Is(next.Check(s.Floor()), ErrStale) {
		t.Fatal("recovery generation")
	}
}
