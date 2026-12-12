package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/gateway"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

type countingInbox struct{ calls int }

func (i *countingInbox) Insert(context.Context, gateway.Scope, []byte) error {
	i.calls++
	return nil
}

// The node's wire takes frames up to 1 MiB, but the receipt inbox holds at
// most postgres.MaxReceiptFrame bytes. A frame the inbox can never hold is
// the inbox's refusal, so the gateway ends the session as denied rather than
// unavailable, and the node does not reconnect to send the same frame again.
func TestGatewayInboxRefusesAFrameItCanNeverHold(t *testing.T) {
	installation, err := work.ParseID("00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	next := &countingInbox{}
	inbox := GatewayInbox(installation, next)
	scope := gateway.Scope{Installation: installation.String(), Organization: "00000000-0000-4000-8000-000000000002"}
	if err := inbox.Insert(t.Context(), scope, []byte{}); !errors.Is(err, cpipc.ErrDenied) {
		t.Errorf("empty frame: Insert = %v, want the inbox's refusal %v", err, cpipc.ErrDenied)
	}
	if err := inbox.Insert(t.Context(), scope, make([]byte, postgres.MaxReceiptFrame+1)); !errors.Is(err, gateway.ErrInboxFrameTooLarge) {
		t.Errorf("oversized frame: Insert = %v, want %v", err, gateway.ErrInboxFrameTooLarge)
	}
	other := scope
	other.Installation = scope.Organization
	if err := inbox.Insert(t.Context(), other, []byte("frame")); !errors.Is(err, cpipc.ErrDenied) {
		t.Errorf("foreign installation: Insert = %v, want %v", err, cpipc.ErrDenied)
	}
	if err := inbox.Insert(t.Context(), scope, make([]byte, postgres.MaxReceiptFrame)); err != nil || next.calls != 1 {
		t.Fatalf("only the frame at the limit should reach the store: calls=%d err=%v", next.calls, err)
	}
}

// A store with no gateway role is a control plane configuration failure.
func TestGatewayInboxReportsAStoreOfAnotherRoleAsConfiguration(t *testing.T) {
	installation, err := work.ParseID("00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	inbox := GatewayInbox(installation, storeInbox{&postgres.Store{}})
	scope := gateway.Scope{Installation: installation.String(), Organization: "00000000-0000-4000-8000-000000000002"}
	if err := inbox.Insert(t.Context(), scope, []byte("frame")); !errors.Is(err, gateway.ErrInboxConfig) || errors.Is(err, cpipc.ErrDenied) {
		t.Fatalf("Insert into a store of another role = %v, want %v", err, gateway.ErrInboxConfig)
	}
}
