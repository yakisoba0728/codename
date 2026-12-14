package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

func TestDrainIssueWaitsOnlyOnFirstLeaseDenial(t *testing.T) {
	drain := releases.Command{Token: releases.Token{Phase: releases.Drain}}
	denied := signingFailure{cpipc.ErrDenied, "signer-denied"}
	first := ports.LeaseFence{Attempt: 1}
	var pending stagePending
	err := drainIssueResult(drain, first, denied)
	if !errors.As(err, &pending) || pending.RetryAfter() != 2*time.Second {
		t.Fatalf("drain did not wait for fresh readiness: %v", err)
	}
	for _, unchanged := range []error{nil, errcode.WORK003, cpipc.ErrUnavailable, context.Canceled} {
		if got := drainIssueResult(drain, first, unchanged); !errors.Is(got, unchanged) {
			t.Errorf("drain returned %v, want %v", got, unchanged)
		}
	}
	discard := drain
	discard.Discard = true
	for _, other := range []releases.Command{discard, {Token: releases.Token{Phase: releases.Prepare}}} {
		if got := drainIssueResult(other, first, denied); !errors.Is(got, denied) {
			t.Errorf("unrelated refusal changed to %v", got)
		}
	}
	if got := drainIssueResult(drain, ports.LeaseFence{Attempt: 2}, denied); !errors.Is(got, denied) {
		t.Errorf("later attempt lost the normal retry limit: %v", got)
	}
}

type dispatchSignFunc func(context.Context, ports.ApprovedStepRef) (ports.SignedEnvelope, error)

func (f dispatchSignFunc) SignApprovedStep(ctx context.Context, ref ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
	return f(ctx, ref)
}

func TestSignerDenialAfterCancellationIsTheCancellation(t *testing.T) {
	key := ports.StepKey{OrganizationID: ports.ID{1}, OperationID: ports.OperationID{2}, Step: 3, HolderID: ports.ID{4}, TrustGeneration: 5}
	ref := ports.ApprovedStepRef{Key: key, Fence: ports.LeaseFence{Key: key, Attempt: 1}}
	denied := fmt.Errorf("sign: %w", cpipc.ErrDenied)
	for _, tc := range []struct {
		name  string
		check error
		want  error
	}{
		{"cancellation committed", fmt.Errorf("stopped: %w", errcode.WORK003), errcode.WORK003},
		{"still running", nil, denied},
		{"state unreadable", errors.New("store down"), denied},
		{"different generation", errcode.RES001, denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var signed, checked int
			signer := dispatchSigner{
				next: dispatchSignFunc(func(ctx context.Context, got ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
					if ctx != t.Context() || got != ref {
						t.Fatal("signer received a different step")
					}
					signed++
					return ports.SignedEnvelope{}, denied
				}),
				check: func(ctx context.Context, got ports.StepKey) error {
					if signed != 1 || ctx != t.Context() || got != key {
						t.Fatal("cancellation check did not follow the refused step")
					}
					checked++
					return tc.check
				},
			}
			_, err := signer.SignApprovedStep(t.Context(), ref)
			if signed != 1 || checked != 1 || !errors.Is(err, tc.want) {
				t.Fatalf("sign calls=%d checks=%d error=%v, want %v", signed, checked, err, tc.want)
			}
			checkSignerDisposition(t, tc.want, err)
		})
	}
}

func checkSignerDisposition(t *testing.T, want, err error) {
	t.Helper()
	if errors.Is(want, errcode.WORK003) {
		if errors.Is(err, cpipc.ErrDenied) {
			t.Fatal("a cancelled step still qualifies for a signing retry")
		}
	} else if dispatchFailure(err) != "signer-denied" || errors.Is(err, errcode.WORK003) {
		t.Fatalf("wrong disposition for an unconfirmed cancellation: %v", err)
	}
}

func TestDispatchSignerOnlyChecksRefusals(t *testing.T) {
	envelope := ports.SignedEnvelope(ports.NewWirePayload([]byte("signed")))
	for _, input := range []error{nil, cpipc.ErrUnavailable, context.Canceled, postgres.ErrAlreadyDone, errcode.WORK002} {
		signer := dispatchSigner{
			next: dispatchSignFunc(func(context.Context, ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
				return envelope, input
			}),
			check: func(context.Context, ports.StepKey) error {
				t.Fatal("unexpected operation read")
				return nil
			},
		}
		got, err := signer.SignApprovedStep(t.Context(), ports.ApprovedStepRef{})
		if got != envelope || !errors.Is(err, input) {
			t.Fatalf("signing result changed for %v: %v", input, err)
		}
		if errors.Is(input, cpipc.ErrUnavailable) && dispatchFailure(fmt.Errorf("sign: %w", err)) != "signer-unavailable" {
			t.Fatal("unavailable signer lost its label")
		}
	}
}

func TestDispatchFailureLabels(t *testing.T) {
	config, err := workerSupplyConfig(WorkerConfig{}, WorkerDependencies{}, &postgres.Store{})
	if err != nil || config.ClassifyFailure == nil {
		t.Fatalf("worker did not configure failure labels: %v", err)
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "deadline"},
		{context.Canceled, "canceled"},
		{fmt.Errorf("supply: %w", cpipc.ErrUnavailable), "other"},
		{fmt.Errorf("release: %w", cpipc.ErrDenied), "other"},
		{postgres.ErrFenceLost, "store"},
		{postgres.ErrTenantScope, "store"},
		{fmt.Errorf("decode: %w", &json.SyntaxError{}), "codec"},
		{&json.UnmarshalTypeError{}, "codec"},
		{errors.New("anything else"), "other"},
	} {
		if got := config.ClassifyFailure(tc.err); got != tc.want {
			t.Errorf("dispatchFailure(%T) = %s, want %s", tc.err, got, tc.want)
		}
	}
}
