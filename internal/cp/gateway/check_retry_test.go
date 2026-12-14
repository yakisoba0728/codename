package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// flakyAuthority fails the session checks it is told to with err; every
// other check passes.
type flakyAuthority struct {
	gatewayAuthority
	acked    atomic.Bool
	failures atomic.Int32
	calls    atomic.Int32
	err      error
}

func (a *flakyAuthority) Check(context.Context, Peer, string) error {
	a.calls.Add(1)
	if a.acked.Load() && a.failures.Add(-1) >= 0 {
		return a.err
	}
	return nil
}

func receiptFixture(peer Peer, session string) *agentwire.Receipt {
	return &agentwire.Receipt{
		AgentId: peer.Identity.AgentId, TargetId: peer.Identity.TargetId, EnrollmentGeneration: 1, TrustGeneration: 1,
		ReportProof: &agentwire.ReportProof{AgentId: peer.Identity.AgentId, SessionId: session},
	}
}

// R4: the signer's session check fails once without a decision (an IPC or
// database failure) right after the worker committed a receipt. The gateway
// asks again and relays the ack instead of ending the session as
// permission_denied, which the node reads as a refusal and exits on.
func TestReceiptAckSurvivesAnUnavailableSessionCheck(t *testing.T) {
	peer := testPeer()
	cp := &agentwire.HelloResult{SessionId: "00000000-0000-4000-8000-000000000005"}
	l := live{peer: peer, hello: peer.Identity, checkpoint: cp}
	ack := &agentwire.ReceiptAck{}
	authority := &flakyAuthority{err: cpipc.ErrUnavailable}
	authority.failures.Store(1)
	authority.await = func(context.Context) (*agentwire.ReceiptAck, error) {
		authority.acked.Store(true)
		return ack, nil
	}
	g := &Gateway{Authority: authority, Inbox: &receiptInbox{}}
	s, wire := testStream()
	var sequence uint64
	err := g.handle(t.Context(), s, l, receiptFixture(peer, cp.SessionId), &sequence)
	if err != nil || len(wire.out) != 1 || wire.out[0] != ack {
		t.Fatalf("an unavailable check after the ack ended the session: code=%s reason=%s sent=%d",
			agentwire.StreamEndCode(err), endReason(err), len(wire.out))
	}
	if authority.calls.Load() != 3 {
		t.Fatalf("session checks = %d, want the check before the insert, the failed one and its retry", authority.calls.Load())
	}
}

func TestReceiptRetriesOnlyTheAckLookupWithinOneWait(t *testing.T) {
	for _, tc := range []struct {
		name       string
		first      error
		persistent bool
		reason     string
	}{
		{"lost reply", fmt.Errorf("ack: %w", cpipc.ErrUnavailable), false, "none"},
		{"signer down", agentwire.Unavailable(), true, reasonAckUnavailable},
		{"refused", cpipc.ErrDenied, false, reasonAuthorityDenied},
		{"refused during cancellation", errors.Join(cpipc.ErrDenied, context.Canceled), false, reasonAuthorityDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				checkReceiptRetry(t, tc.first, tc.persistent, tc.reason)
			})
		})
	}
}

func checkReceiptRetry(t *testing.T, first error, persistent bool, reason string) {
	t.Helper()
	peer := testPeer()
	cp := &agentwire.HelloResult{SessionId: "00000000-0000-4000-8000-000000000005"}
	l := live{peer: peer, hello: peer.Identity, checkpoint: cp}
	ack := &agentwire.ReceiptAck{CommittedReportSequence: 1}
	receipt := receiptFixture(peer, cp.SessionId)
	receipt.ReportProof.ReportSequence = 1
	calls := 0
	start := time.Now()
	inbox := &receiptInbox{}
	authority := &gatewayAuthority{await: func(ctx context.Context) (*agentwire.ReceiptAck, error) {
		calls++
		if until, ok := ctx.Deadline(); !ok || until.After(start.Add(agentwire.ReceiptAckWait)) || ctx.Err() != nil {
			t.Fatalf("ack lookup %d outside the original wait", calls)
		}
		if calls == 1 || persistent {
			return nil, first
		}
		return ack, nil
	}}
	g := &Gateway{Authority: authority, Inbox: inbox}
	s, wire := testStream()
	err := g.receipt(t.Context(), s, l, receipt)
	if inbox.calls != 1 || endReason(err) != reason {
		t.Fatalf("inserts=%d end=%v reason=%s", inbox.calls, err, endReason(err))
	}
	switch reason {
	case "none":
		if err != nil || calls != 2 || len(wire.out) != 1 || wire.out[0] != ack {
			t.Fatalf("recovery: calls=%d sent=%d err=%v", calls, len(wire.out), err)
		}
	case reasonAuthorityDenied:
		if !agentwire.IsDenied(err) || calls != 1 || len(wire.out) != 0 {
			t.Fatalf("refusal: calls=%d sent=%d err=%v", calls, len(wire.out), err)
		}
	case reasonAckUnavailable:
		if !agentwire.IsUnavailable(err) || calls < 2 || len(wire.out) != 0 || time.Since(start) != agentwire.ReceiptAckWait {
			t.Fatalf("timeout: calls=%d sent=%d err=%v elapsed=%v", calls, len(wire.out), err, time.Since(start))
		}
	}
}

// A check that keeps failing without a decision ends the session as
// unavailable, so the node reconnects and sends its receipt again; a refusal
// still ends it as permission_denied at once, without a retry.
func TestSessionCheckRetriesOnlyFailuresWithoutADecision(t *testing.T) {
	peer := testPeer()
	for _, c := range []struct {
		name   string
		err    error
		code   string
		reason string
		once   bool
	}{
		{"signer unavailable", cpipc.ErrUnavailable, "unavailable", reasonAuthorityUnavailable, false},
		{"database failure", fmt.Errorf("%w: pq: connection reset", cpipc.ErrUnavailable), "unavailable", reasonAuthorityUnavailable, false},
		{"unplaced failure", errors.New("revoked"), "permission_denied", reasonAuthorityDenied, true},
		{"signer refused", cpipc.ErrDenied, "permission_denied", reasonAuthorityDenied, true},
		{"refused over the wire", agentwire.Denied(), "permission_denied", reasonAuthorityDenied, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			authority := &flakyAuthority{err: c.err}
			authority.acked.Store(true)
			authority.failures.Store(1 << 20)
			g := &Gateway{Authority: authority}
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			err := g.check(ctx, peer, "")
			if agentwire.StreamEndCode(err) != c.code || endReason(err) != c.reason {
				t.Fatalf("check = %s/%s, want %s/%s", agentwire.StreamEndCode(err), endReason(err), c.code, c.reason)
			}
			if calls := authority.calls.Load(); c.once != (calls == 1) {
				t.Fatalf("checks = %d; a refusal is asked once, a failure without a decision again", calls)
			}
		})
	}
}

// The quarantine lookup is retried the same way: a failed lookup is not a
// quarantine, and an active quarantine is refused at once.
func TestQuarantineLookupFailureIsNotARefusal(t *testing.T) {
	peer := testPeer()
	store := &failingQuarantine{err: errors.New("pq: connection reset")}
	g := &Gateway{Quarantine: store}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := g.checkQuarantine(ctx, peer); agentwire.StreamEndCode(err) != "unavailable" || endReason(err) != reasonQuarantineError {
		t.Fatalf("failed quarantine lookup = %s/%s", agentwire.StreamEndCode(err), endReason(err))
	}
	store.err = nil
	store.incident.Ref, store.incident.DetectedAt = quarantineRef(peer), time.Now()
	if err := g.checkQuarantine(t.Context(), peer); !agentwire.IsDenied(err) || endReason(err) != reasonQuarantineActive {
		t.Fatalf("active quarantine = %v (%s)", err, endReason(err))
	}
}

// A periodic check that cancels the connection ends the stream with its own
// code, so an unavailable signer does not reach the node as a refusal.
func TestRelayEndKeepsTheCheckFailure(t *testing.T) {
	conn := &connection{}
	if err := relayEnd(make(chan struct{}), conn); !agentwire.IsDenied(err) {
		t.Fatalf("a canceled relay without a check failure = %v", err)
	}
	conn.failure.record(ended(reasonAuthorityUnavailable, agentwire.Unavailable()))
	if err := relayEnd(make(chan struct{}), conn); agentwire.StreamEndCode(err) != "unavailable" || endReason(err) != reasonAuthorityUnavailable {
		t.Fatalf("relay end = %v (%s)", err, endReason(err))
	}
}
