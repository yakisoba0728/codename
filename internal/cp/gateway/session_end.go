package gateway

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// Fixed labels that name why the gateway refused a session check. They carry
// no runtime data, so the session end warning can print them.
const (
	reasonCertExpired          = "cert-expired"
	reasonAuthorityDenied      = "authority-denied"
	reasonAuthorityUnavailable = "authority-unavailable"
	reasonQuarantineActive     = "quarantine-active"
	reasonQuarantineError      = "quarantine-error"
	reasonReceiptMismatch      = "receipt-mismatch"
	reasonAckUnavailable       = "ack-unavailable"
	reasonSuperseded           = "superseded"
	reasonInboxDenied          = "inbox-denied"
	reasonInboxUnavailable     = "inbox-unavailable"
	reasonInboxFrameTooLarge   = "inbox-frame-too-large"
)

// sessionEnd is the error the gateway ends a session with, labelled by the
// fixed reason it refused; the Connect code stays that of err.
type sessionEnd struct {
	reason string
	err    error
}

func (e sessionEnd) Error() string { return e.err.Error() }
func (e sessionEnd) Unwrap() error { return e.err }

func ended(reason string, err error) error { return sessionEnd{reason: reason, err: err} }

// endReason is the fixed label of a labelled session end, or "none".
func endReason(err error) string {
	var end sessionEnd
	if errors.As(err, &end) {
		return end.reason
	}
	return "none"
}

// sessionFailure keeps the labelled check failure that canceled a
// connection, so the relay ends the stream with it instead of a bare refusal.
type sessionFailure struct{ end atomic.Pointer[sessionEnd] }

func (f *sessionFailure) record(err error) {
	var end sessionEnd
	if errors.As(err, &end) {
		f.end.CompareAndSwap(nil, &end)
	}
}

func (f *sessionFailure) cause() error {
	if end := f.end.Load(); end != nil {
		return *end
	}
	return nil
}

// Retry dropped or timed-out signer calls only when the signer made no decision.
func undecidedFailure(err error) bool {
	return errors.Is(err, cpipc.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) || agentwire.IsUnavailable(err)
}

// Treat unknown errors as refusals. An authority may use its own error for
// revoked nodes, which must not enter a reconnect loop.
func deniedByAuthority(err error) bool {
	return err != nil && (errors.Is(err, cpipc.ErrDenied) || agentwire.IsDenied(err) || !undecidedFailure(err))
}

// Only an undecided failure lets the node reconnect and resend the frame.
func authorityEnd(err error) error {
	if deniedByAuthority(err) {
		return ended(reasonAuthorityDenied, agentwire.Denied())
	}
	return ended(reasonAuthorityUnavailable, agentwire.Unavailable())
}

// Backoff doubles from checkRetry up to checkRetryMax.
const (
	checkRetry    = 50 * time.Millisecond
	checkRetryMax = time.Second
)

// retryAuthority is for repeatable signer calls only. A refusal is final,
// even when a transport error accompanied it.
func retryAuthority(ctx context.Context, reason string, call func(context.Context) error) error {
	return retryCheck(ctx, reason, func(ctx context.Context) error {
		err := call(ctx)
		if deniedByAuthority(err) {
			return ended(reasonAuthorityDenied, agentwire.Denied())
		}
		return err
	})
}

// retryCheck runs one session check until it passes, the authority refuses
// it (a sessionEnd), or ctx ends. A failure without a decision, such as a
// signer IPC call that was dropped or a database error, is asked again
// within ctx and then ends the session as unavailable with reason, never as
// a refusal: the node reconnects and sends its unacknowledged receipts again.
// The check never passes without the authority's answer.
func retryCheck(ctx context.Context, reason string, check func(context.Context) error) error {
	delay := checkRetry
	for ctx.Err() == nil {
		err := check(ctx)
		var end sessionEnd
		if err == nil || errors.As(err, &end) {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ended(reason, agentwire.Unavailable())
		case <-timer.C:
		}
		delay = min(2*delay, checkRetryMax)
	}
	return ended(reason, agentwire.Unavailable())
}
