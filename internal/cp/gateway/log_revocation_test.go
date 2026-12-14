package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"testing"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// afterCommitLogs runs after runs once the first frame is committed, so the
// change lands between the first and the second frame of one open stream.
type afterCommitLogs struct {
	fakeLogs
	after func()
}

func (l *afterCommitLogs) OpenLogs(ctx context.Context, peer Peer, hello *agentwire.DataStreamHello) (LogCommit, error) {
	commit, err := l.fakeLogs.OpenLogs(ctx, peer, hello)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, frame agentwire.Message) (*agentwire.LogAck, error) {
		ack, err := commit(ctx, frame)
		if l.calls == 1 {
			l.after()
		}
		return ack, err
	}, nil
}

// An open log data stream re-checks the node's authority and the control
// session that bound it on every frame (SEC-REQ-003/004).
func TestOpenLogStreamEndsWhenNodeIsRevoked(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*gatewayAuthority, *Gateway, *connection)
	}{
		{"revoked mid-stream", func(a *gatewayAuthority, _ *Gateway, _ *connection) { a.err = cpipc.ErrDenied }},
		{"control session ended mid-stream", func(_ *gatewayAuthority, g *Gateway, conn *connection) {
			conn.cancel()
			g.release(conn)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer := testPeer()
			cert := &x509.Certificate{Raw: []byte("test cert"), NotAfter: peer.ExpiresAt}
			peer.Fingerprint = sha256.Sum256(cert.Raw)
			authority := &gatewayAuthority{peer: peer}
			logs := &afterCommitLogs{}
			g := &Gateway{Authority: authority, Logs: logs}
			hello := &agentwire.DataStreamHello{SessionId: peer.Identity.AgentId, Cursor: &agentwire.SpoolCursor{}, Grant: []byte{1}}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			conn := &connection{ctx: ctx, cancel: cancel, peer: peer}
			if err := g.promote(ctx, conn, hello.SessionId); err != nil {
				t.Fatal(err)
			}
			defer g.release(conn)
			g.bindLogSession(conn, hello.SessionId)
			logs.after = func() { tc.end(authority, g, conn) }

			s, wire := testStream(hello, &agentwire.LogBatch{}, &agentwire.LogBatch{})
			s.transport.cert = cert
			err := g.openLogs(context.WithValue(t.Context(), peerKey{}, s.transport), wire)
			if !agentwire.IsDenied(err) || len(wire.out) != 1 || logs.calls != 1 {
				t.Fatalf("stream after the flip: err=%v, acks=%d, commits=%d; want denied, 1, 1", err, len(wire.out), logs.calls)
			}
		})
	}
}
