package session

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestClockStepAndDriftRequireFreshHello(t *testing.T) {
	now := time.Now()
	anchor := establish(now, now, now)
	for _, delta := range []time.Duration{-1500 * time.Millisecond, -time.Second, -999 * time.Millisecond, 0, time.Second, time.Minute} {
		_, safe := anchor.estimateElapsed(time.Minute, time.Minute+delta)
		if safe != (delta.Abs() < time.Second) {
			t.Fatalf("wall shift %s safe=%t", delta, safe)
		}
	}
	// A normal session can also exhaust its drift budget without a step.
	last := 4 * time.Second * 10000
	if _, safe := anchor.estimate(now.Add(last)); !safe {
		t.Fatal("drift budget expired before the allowed boundary")
	}
	stale := now.Add(last + time.Second)
	err := anchor.validWindow(stale, stale.Add(time.Second*30), stale, stale, time.Minute)
	if !Transient(err) || FailureReason(err) != "clock-refresh" {
		t.Fatalf("stale clock did not request a new session: %v", err)
	}
	for _, err := range []error{
		anchor.validWindow(stale, stale, stale, stale, time.Minute),
		anchor.validWindow(now, now.Add(time.Second), now, now, time.Minute),
		establish(now.Add(2*time.Minute), now, now).validWindow(now, now.Add(30*time.Second), now, now, time.Minute),
	} {
		if !errors.Is(err, ErrAuthority) || Transient(err) {
			t.Fatalf("invalid timing must remain a terminal error: %v", err)
		}
	}
	fresh := establish(stale, stale, stale)
	if err := fresh.validWindow(stale, stale.Add(30*time.Second), stale, stale, time.Minute); err != nil {
		t.Fatalf("fresh session did not have its own time anchor: %v", err)
	}
}

func TestStaleClockStopsBeforeWorkOrLease(t *testing.T) {
	s, _, _, r, _ := fakeSession()
	now := time.Now()
	past := now.Add(-12 * time.Hour)
	hello := workcodec.Clone(s.Identity)
	s.Compatibility.Apply(hello)
	cp := &workcodec.HelloResult{Capabilities: hello.Capabilities, AgentId: sessionID, SessionId: sessionID}
	l := &live{Session: s, hello: hello, cp: cp, writable: true, time: establish(past, past, past), leaseUntil: now.Add(15 * time.Second)}
	input, err := workcodec.DecodeEnvelopeInput([]byte{0x52, 0})
	if err != nil {
		t.Fatal(err)
	}
	envelope := &workcodec.SignedEnvelope{Input: input, IssuedAt: workcodec.Timestamp(now), ExpiresAt: workcodec.Timestamp(now.Add(time.Minute))}
	if err := l.execute(t.Context(), envelope); !errors.Is(err, errClockRefresh) || len(r.applied) != 0 {
		t.Fatalf("work with a stale anchor: %v", err)
	}
	lease := testLease(cp, &workcodec.Heartbeat{Sequence: 5})
	l.leaseUntil = time.Time{}
	if err := l.verifyLease(t.Context(), lease, 5, now); !errors.Is(err, errClockRefresh) || !l.leaseUntil.IsZero() {
		t.Fatalf("lease with a stale anchor: %v", err)
	}
	lease.Sequence++
	if err := l.verifyLease(t.Context(), lease, 5, now); !errors.Is(err, ErrAuthority) || Transient(err) {
		t.Fatalf("wrong session binding lost priority: %v", err)
	}
}

func TestIdleClockRefreshAndConcurrentRefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		past := now.Add(-4 * time.Second * 10000)
		l := &live{time: establish(past, past, past), writable: true}
		err := l.run(t.Context())
		if !Transient(err) || FailureReason(err) != "clock-refresh" || time.Since(now) != time.Second {
			t.Fatalf("idle refresh after %s: %v", time.Since(now), err)
		}
		r := &endRecorder{end: agentwire.Denied()}
		if end := r.explain(t.Context(), err); !Refused(end) || Transient(end) {
			t.Fatalf("clock refresh masked a refusal: %v", end)
		}
	})
}
