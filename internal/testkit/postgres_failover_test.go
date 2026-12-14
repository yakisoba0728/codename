//go:build integration

package testkit

import (
	"context"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

// The HTTP server flushes its last summaries in t.Cleanup, after the test
// context has ended. A pool with no idle connections must still be able to dial.
func TestDatabaseProxyAcceptsCleanupConnections(t *testing.T) {
	upstream, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = upstream.Close() })
	proxy, err := newDatabaseProxy(t.Context(), upstream.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(proxy.close)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
		defer cancel()
		deadline, _ := ctx.Deadline()
		dial := LoopbackDialer(netip.MustParseAddr("127.0.0.1"))
		client, err := dial(ctx, "tcp", proxy.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = client.Close() }()
		if err := client.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		if err := upstream.(*net.TCPListener).SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		db, err := upstream.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		if err := db.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(db, "ok"); err != nil {
			t.Fatal(err)
		}
		var got [2]byte
		if _, err := io.ReadFull(client, got[:]); err != nil || string(got[:]) != "ok" {
			t.Fatalf("last connection through the proxy: %q, %v", got, err)
		}
	})
}
