package bootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/cp/gateway"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

const roleSession = "00000000-0000-4000-8000-000000000005"

func TestGatewayRoleServerNetworkOffer(t *testing.T) {
	gauges := []string{agentwire.ServerMetricsCapability}
	withNetwork := []string{agentwire.ServerMetricsCapability, agentwire.ServerNetworkMetricsCapability}
	for _, tc := range []struct {
		server bool
		caps   []string
		want   bool
	}{
		{true, nil, false}, {true, gauges, false}, {false, withNetwork, false}, {true, withNetwork, true},
	} {
		client := gatewaySessionClient{func(_ context.Context, req cpipc.GatewaySessionRequest) (cpipc.GatewaySessionResult, error) {
			if req.Action != "offer" || req.NetworkMetrics != tc.want {
				t.Fatalf("unexpected network request for %v: %v", tc.caps, req.NetworkMetrics)
			}
			frame, err := agentwire.Encode(&agentwire.HelloResult{ProtocolVersion: 1})
			return cpipc.GatewaySessionResult{Frame: frame}, err
		}}
		hello := &agentwire.Hello{Capabilities: withNetwork}
		if tc.server {
			hello.TargetKind = agentwire.ServerTarget
		}
		if _, err := client.Checkpoint(t.Context(), gateway.Peer{}, hello, 1, tc.caps); err != nil {
			t.Fatal(err)
		}
	}
}

// undecidedSignerCall is how the gateway reads a signer call that reached no decision:
// it ends the session as unavailable, so the node connects again.
func undecidedSignerCall(err error) bool {
	return errors.Is(err, cpipc.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) || agentwire.IsUnavailable(err)
}

func roleHandshake(t *testing.T, authority gateway.Authority) (checkpoint, confirm error) {
	t.Helper()
	peer := gateway.Peer{Leaf: []byte("leaf")}
	_, checkpoint = authority.Checkpoint(t.Context(), peer, &agentwire.Hello{}, 1, nil)
	_, confirm = authority.Confirm(t.Context(), peer, &agentwire.HelloResult{SessionId: roleSession, ProtocolVersion: 1}, &agentwire.JournalProof{})
	return checkpoint, confirm
}

// N5: the gateway role configured by CODENAME_GATEWAY_SIGNER_SOCKET sends
// the handshake to the signer over IPC. While the signer restarts its socket
// is gone; the checkpoint and the confirmation reach no decision and must
// keep the node reconnecting, as the standard gateway does, not refuse it.
func TestGatewayRoleHandshakeKeepsAnUnreachableSignerUndecided(t *testing.T) {
	endpoint := cpipc.Endpoint{Path: filepath.Join(t.TempDir(), "signer.sock"), PeerUID: uint32(os.Geteuid()) + 1}
	deps, err := NewGatewaySessionDependencies(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, confirm := roleHandshake(t, deps.Authority)
	for step, err := range map[string]error{"checkpoint": checkpoint, "confirmation": confirm} {
		if agentwire.IsDenied(err) || !undecidedSignerCall(err) {
			t.Errorf("%s with the signer down ended %s (%v); the node would stop reconnecting", step, agentwire.StreamEndCode(err), err)
		}
	}
}

// The role's handshake reads the signer's answers as the standard gateway
// does: a refusal stays one, a call without a decision stays undecided, and
// an answer it cannot read is undecided too.
func TestGatewayRoleHandshakeTellsRefusalsApart(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		result cpipc.GatewaySessionResult
		denied bool
	}{
		{"refused", cpipc.ErrDenied, cpipc.GatewaySessionResult{}, true},
		{"signer down", cpipc.ErrUnavailable, cpipc.GatewaySessionResult{}, false},
		{"store failure", errors.Join(cpipc.ErrUnavailable, errors.New("pq: connection reset")), cpipc.GatewaySessionResult{}, false},
		{"deadline", context.DeadlineExceeded, cpipc.GatewaySessionResult{}, false},
		{"unreadable answer", nil, cpipc.GatewaySessionResult{Frame: []byte{0xff}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			client := gatewaySessionClient{func(context.Context, cpipc.GatewaySessionRequest) (cpipc.GatewaySessionResult, error) {
				return c.result, c.err
			}}
			checkpoint, confirm := roleHandshake(t, client)
			for step, err := range map[string]error{"checkpoint": checkpoint, "confirmation": confirm} {
				if err == nil {
					t.Fatalf("%s passed", step)
				}
				if denied := agentwire.IsDenied(err) || errors.Is(err, cpipc.ErrDenied); denied != c.denied || !c.denied && !undecidedSignerCall(err) {
					t.Errorf("%s ended %s (%v), want denied=%v", step, agentwire.StreamEndCode(err), err, c.denied)
				}
			}
		})
	}
	// A checkpoint for another protocol version is the signer's answer, and
	// stays a refusal.
	client := gatewaySessionClient{func(context.Context, cpipc.GatewaySessionRequest) (cpipc.GatewaySessionResult, error) {
		frame, err := agentwire.Encode(&agentwire.HelloResult{ProtocolVersion: 2})
		return cpipc.GatewaySessionResult{Frame: frame}, err
	}}
	if _, err := client.Checkpoint(t.Context(), gateway.Peer{}, &agentwire.Hello{}, 1, nil); !agentwire.IsDenied(err) {
		t.Fatalf("a checkpoint for another protocol ended %v", err)
	}
}

func TestGatewayRoleAckKeepsInvalidSignerRepliesUndecided(t *testing.T) {
	scope := gateway.Scope{Agent: "00000000-0000-4000-8000-000000000003", Session: roleSession, TrustGeneration: 2, EnrollmentGeneration: 1}
	encode := func(sequence uint64, session string) []byte {
		t.Helper()
		frame, err := agentwire.Encode(&agentwire.ReceiptAck{
			AgentId: scope.Agent, SessionId: session, TrustGeneration: scope.TrustGeneration,
			EnrollmentGeneration: scope.EnrollmentGeneration, CommittedReportSequence: sequence,
		})
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	for _, tc := range []struct {
		name      string
		frame     []byte
		err, want error
	}{
		{"empty", nil, nil, cpipc.ErrUnavailable},
		{"unreadable", []byte{0xff}, nil, cpipc.ErrUnavailable},
		{"wrong sequence", encode(2, roleSession), nil, cpipc.ErrUnavailable},
		{"wrong session", encode(1, scope.Agent), nil, cpipc.ErrUnavailable},
		{"refused", nil, cpipc.ErrDenied, cpipc.ErrDenied},
		{"committed", encode(1, roleSession), nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := gatewaySessionClient{func(_ context.Context, req cpipc.GatewaySessionRequest) (cpipc.GatewaySessionResult, error) {
				if req.Action != "ack" || req.Session.String() != roleSession || req.Sequence != 1 {
					t.Fatal("unexpected signer request")
				}
				return cpipc.GatewaySessionResult{Frame: tc.frame}, tc.err
			}}
			ack, err := client.AwaitAck(t.Context(), gateway.Peer{}, scope, 1)
			if !errors.Is(err, tc.want) || (ack != nil) != (tc.want == nil) {
				t.Fatalf("ack=%v err=%v, want error %v", ack, err, tc.want)
			}
		})
	}
}
