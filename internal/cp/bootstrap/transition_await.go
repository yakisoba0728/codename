package bootstrap

import (
	"context"
	"errors"
	"time"

	"github.com/codename-dev/codename/internal/ports"
)

// transitionObservationWait keeps the wait and one more review inside the
// 15-second management request limit (N9 R-1).
const (
	transitionObservationWait  = 10 * time.Second
	transitionObservationRetry = 250 * time.Millisecond
)

// awaitTransitionObservation repeats a transition review while the signer
// reports only that the worker has not stored the report at its floor. Each
// call is its own signer request and transaction; no caller lock is held.
func awaitTransitionObservation(ctx context.Context, wait time.Duration, review func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	deadline, _ := ctx.Deadline()
	for ctx.Err() == nil {
		err := review(ctx)
		if !errors.Is(err, ports.ErrTransitionObservationPending) {
			if err != nil && ctx.Err() != nil {
				// An in-flight review can exhaust this budget as well. It
				// did not establish that the evidence changed.
				return ports.ErrTransitionObservationPending
			}
			return err
		}
		if time.Until(deadline) <= transitionObservationRetry {
			return err
		}
		timer := time.NewTimer(transitionObservationRetry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
	}
	return ports.ErrTransitionObservationPending
}
