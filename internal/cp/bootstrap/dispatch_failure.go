package bootstrap

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// Check a denial at the signing boundary, before a retry can hide its cause.
// Supply intake and route finalization use the same IPC errors as signing.
type dispatchSigner struct {
	next  cpipc.StepSigner
	check func(context.Context, ports.StepKey) error
}

func (s dispatchSigner) SignApprovedStep(ctx context.Context, ref ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
	envelope, err := s.next.SignApprovedStep(ctx, ref)
	switch {
	case errors.Is(err, cpipc.ErrDenied):
		// Stop only this delivery. Cancellation settlement and late receipts
		// still belong to the operation's normal reconciliation path.
		if errors.Is(s.check(ctx, ref.Key), errcode.WORK003) {
			return ports.SignedEnvelope{}, errcode.WORK003
		}
		err = signingFailure{err, "signer-denied"}
	case errors.Is(err, cpipc.ErrUnavailable):
		err = signingFailure{err, "signer-unavailable"}
	}
	return envelope, err
}

type signingFailure struct {
	error
	label string
}

func (e signingFailure) Unwrap() error { return e.error }

func dispatchFailure(err error) string {
	var signing signingFailure
	var syntax *json.SyntaxError
	var unmarshal *json.UnmarshalTypeError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &signing):
		return signing.label
	case errors.As(err, &syntax), errors.As(err, &unmarshal):
		return "codec"
	case errors.Is(err, postgres.ErrFenceLost), errors.Is(err, postgres.ErrLeaseBusy), errors.Is(err, postgres.ErrNotFound),
		errors.Is(err, postgres.ErrTenantScope), postgres.TemporaryConnectionError(err):
		return "store"
	default:
		return "other"
	}
}
