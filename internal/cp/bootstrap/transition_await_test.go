package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestAwaitTransitionObservationRetriesOnlyThePendingReview(t *testing.T) {
	for _, test := range []struct {
		name    string
		results []error
		want    error
		calls   int
	}{
		{name: "stored while waiting", results: []error{ports.ErrTransitionObservationPending, ports.ErrTransitionObservationPending, nil}, calls: 3},
		{name: "other failure answers at once", results: []error{errcode.RUN002}, want: errcode.RUN002, calls: 1},
		{name: "evidence changed while waiting", results: []error{ports.ErrTransitionObservationPending, errcode.PLAN003}, want: errcode.PLAN003, calls: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			err := awaitTransitionObservation(t.Context(), 5*time.Second, func(context.Context) error {
				calls++
				return test.results[calls-1]
			})
			if !errors.Is(err, test.want) || (test.want == nil && err != nil) || calls != test.calls {
				t.Fatalf("got %v after %d reviews, want %v after %d", err, calls, test.want, test.calls)
			}
		})
	}
	t.Run("never stored", func(t *testing.T) {
		calls, started := 0, time.Now()
		err := awaitTransitionObservation(t.Context(), time.Second, func(context.Context) error {
			calls++
			return ports.ErrTransitionObservationPending
		})
		if !errors.Is(err, ports.ErrTransitionObservationPending) || calls < 2 || time.Since(started) > 2*time.Second {
			t.Fatalf("got %v after %d reviews in %s", err, calls, time.Since(started))
		}
	})
}

func TestAdoptionPlanAwaitsTheReviewOfItsInput(t *testing.T) {
	var got []ports.TransitionAdoptionRequest
	registry := releasePlanRegistry{await: func(_ context.Context, request ports.TransitionAdoptionRequest) error {
		got = append(got, request)
		return nil
	}}
	scope := model.ScopeRef{OrganizationID: work.ID{1}}
	input, err := json.Marshal(map[string]any{"baseGeneration": 1, "resourceRef": work.ID{2}, "targetRef": work.ID{3}, "reason": "r"})
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.AwaitTransitionReview(t.Context(), scope, work.ID{4}, input); err != nil {
		t.Fatal(err)
	}
	want := ports.TransitionAdoptionRequest{Scope: scope, Operation: work.ID{4}, Resource: work.ID{2}, Target: work.ID{3}}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("awaited %+v, want %+v", got, want)
	}
	if err := registry.AwaitTransitionReview(t.Context(), scope, work.ID{4}, json.RawMessage(`{}`)); err != nil || len(got) != 1 {
		t.Fatalf("an input without references waited: %v, %d", err, len(got))
	}
}

func TestAwaitedTransitionConfirmKeepsItsAnswers(t *testing.T) {
	for _, test := range []struct {
		name string
		last error
		want error
	}{
		{name: "confirmed", last: nil, want: nil},
		{name: "observation never stored", last: ports.ErrTransitionObservationPending, want: errcode.RUN002},
		{name: "evidence changed", last: errors.New("denied"), want: errcode.PLAN003},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			confirm := awaitedTransitionConfirm(func(context.Context, ports.TransitionAdoptionConfirmation) error {
				calls++
				if calls == 1 {
					return ports.ErrTransitionObservationPending
				}
				return test.last
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			err := confirm(ctx, ports.TransitionAdoptionConfirmation{})
			if !errors.Is(err, test.want) || (test.want == nil && err != nil) || calls < 2 {
				t.Fatalf("got %v after %d confirmations, want %v", err, calls, test.want)
			}
			// Only the never-stored case may tell the caller to apply again.
			if retryable := errors.Is(test.last, ports.ErrTransitionObservationPending); errcode.Retryable(err) != retryable {
				t.Fatalf("retryable = %t for %v, want %t", errcode.Retryable(err), err, retryable)
			}
		})
	}
}

func TestTransitionReviewBoundsInFlightRequests(t *testing.T) {
	const budget = time.Second
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	err := awaitTransitionObservation(ctx, budget, func(call context.Context) error {
		calls++
		if deadline, ok := call.Deadline(); !ok || time.Until(deadline) > budget {
			t.Fatal("signer request did not inherit the observation deadline")
		}
		cancel()
		return call.Err()
	})
	if !errors.Is(err, ports.ErrTransitionObservationPending) || calls != 1 {
		t.Fatalf("cancelled review: %v after %d calls", err, calls)
	}
	err = awaitTransitionObservation(ctx, budget, func(context.Context) error {
		t.Fatal("started a review after cancellation")
		return nil
	})
	if !errors.Is(err, ports.ErrTransitionObservationPending) {
		t.Fatalf("cancellation was treated as changed evidence: %v", err)
	}
}

// N9 R-3 test 2: an apply that outlasts the wait answers the retryable case and
// leaves everything for the same plan to be confirmed again once stored.
func TestTimedOutAdoptionConfirmCanBeAppliedAgain(t *testing.T) {
	stored := false
	var seen []ports.TransitionAdoptionConfirmation
	confirm := awaitedTransitionConfirm(func(_ context.Context, request ports.TransitionAdoptionConfirmation) error {
		seen = append(seen, request)
		if !stored {
			return ports.ErrTransitionObservationPending
		}
		return nil
	})
	request := ports.TransitionAdoptionConfirmation{PlanID: model.PlanID{1}, Digest: work.Digest{2}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := confirm(ctx, request)
	var marked errcode.Case
	if !errors.As(err, &marked) || marked != (errcode.Case{Code: errcode.RUN002, ID: errcode.ObservationPending}) || !errcode.Retryable(err) {
		t.Fatalf("first apply answered %v", err)
	}
	stored = true
	if err := confirm(t.Context(), request); err != nil {
		t.Fatalf("second apply of the same plan: %v", err)
	}
	for _, got := range seen {
		if got != request {
			t.Fatalf("confirmed %+v, want the same plan %+v", got, request)
		}
	}
}

func TestPlanTransitionReviewMarksOnlyTheWaitingCase(t *testing.T) {
	for _, test := range []struct {
		name      string
		err       error
		retryable bool
	}{
		{name: "waiting for the stored observation", err: ports.ErrTransitionObservationPending, retryable: true},
		{name: "wrapped waiting signal", err: errTransitionObservationPending, retryable: true},
		{name: "any other failure", err: errors.New("lease expired")},
	} {
		review := planTransitionReview(func(context.Context, ports.TransitionAdoptionRequest) (ports.TransitionAdoptionEvidence, error) {
			return ports.TransitionAdoptionEvidence{}, test.err
		})
		_, err := review(t.Context(), ports.TransitionAdoptionRequest{})
		problem, perr := errcode.ToProblem(err, "00000000-0000-4000-8000-000000000001")
		if perr != nil || !errors.Is(err, errcode.RUN002) || problem.Status != 422 || problem.Retryable != test.retryable ||
			(problem.Detail == errcode.RUN002.Error()) {
			t.Errorf("%s: %v %+v %v", test.name, err, problem, perr)
		}
		if entry, _ := errcode.LookupCase(errcode.RUN002, errcode.ObservationPending); (problem.Detail == entry.Detail) != test.retryable {
			t.Errorf("%s: detail %q", test.name, problem.Detail)
		}
	}
}
