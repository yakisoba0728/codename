package gateway

import (
	"context"
	"errors"
	"log/slog"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// ErrInboxFrameTooLarge refuses a frame that cannot fit on any retry.
var ErrInboxFrameTooLarge = errors.New("frame exceeds the receipt inbox limit")

// ErrInboxConfig marks a gateway store configuration failure. The node can
// resend its frame once the control plane recovers.
var ErrInboxConfig = errors.New("receipt inbox store is misconfigured")

// inboxEnd refuses invalid scopes and frames that can never fit. Store
// failures leave the receipt unacknowledged for the next session.
func inboxEnd(ctx context.Context, scope Scope, frame string, err error) error {
	refused := errors.Is(err, cpipc.ErrDenied) || agentwire.IsDenied(err)
	slog.WarnContext(ctx, "agent frame not queued in the receipt inbox", "agent_id", scope.Agent,
		"frame", frame, "inbox_failure", inboxFailure(err, refused))
	if errors.Is(err, ErrInboxFrameTooLarge) {
		return ended(reasonInboxFrameTooLarge, agentwire.Denied())
	}
	if refused {
		return ended(reasonInboxDenied, agentwire.Denied())
	}
	return ended(reasonInboxUnavailable, agentwire.Unavailable())
}

func inboxFailure(err error, refused bool) string {
	switch {
	case errors.Is(err, ErrInboxFrameTooLarge):
		return "frame-too-large"
	case refused:
		return "denied"
	case errors.Is(err, ErrInboxConfig):
		return "config"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	default:
		return "store"
	}
}
