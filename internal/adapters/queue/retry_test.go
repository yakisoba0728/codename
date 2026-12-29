package queue

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/riverqueue/river"
)

type providerRetryHint time.Duration

func (providerRetryHint) Error() string               { return "private provider message" }
func (providerRetryHint) Unwrap() error               { return errcode.PROVIDER002 }
func (d providerRetryHint) RetryAfter() time.Duration { return time.Duration(d) }

func TestStepRetryHintsAndExecutorWaitFailures(t *testing.T) {
	job := &river.Job[stepDelivery]{}
	for _, test := range []struct {
		name string
		err  error
		want error
	}{
		{"no hint", providerRetryHint(0), errcode.PROVIDER002},
		{"expired hint", providerRetryHint(-time.Second), errcode.PROVIDER002},
		{"positive hint", delayDelivery{}, &river.JobSnoozeError{}},
		{"already done", deliveryDone{}, nil},
		{"held", errcode.WORK002, nil},
		{"stopped", errors.Join(errcode.WORK003, delayDelivery{}), &river.JobCancelError{}},
		{"stale generation", errcode.AGENT003, &river.JobCancelError{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, waiting := range []bool{false, true} {
				w := stepWorker{
					handle: func(context.Context, ports.DispatchNotice) error {
						if waiting {
							return fixtureExecutorUnavailable{}
						}
						return test.err
					},
					recordExecutorWait: func(context.Context, ports.DispatchNotice) (time.Duration, error) {
						return 0, test.err
					},
				}
				err := w.Work(t.Context(), job)
				if !errors.Is(err, test.want) {
					t.Fatalf("waiting=%t returned %v, want %v", waiting, err, test.want)
				}
				if errors.Is(err, errcode.PROVIDER002) && err.Error() != errcode.PROVIDER002.Error() {
					t.Fatalf("provider failure leaked to River: %v", err)
				}
			}
		})
	}
}

func TestWorkerShutdownPreservesInterruptedJobs(t *testing.T) {
	for _, canceledBeforeStart := range []bool{true, false} {
		for _, kind := range []string{"step", "notification", "periodic"} {
			t.Run(fmt.Sprintf("%s/before=%t", kind, canceledBeforeStart), func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if canceledBeforeStart {
					cancel()
				}
				called := false
				interrupted := func(ctx context.Context) error {
					called = true
					cancel()
					return fmt.Errorf("private context: %w", ctx.Err())
				}
				var err error
				switch kind {
				case "step":
					w := stepWorker{handle: func(ctx context.Context, _ ports.DispatchNotice) error { return interrupted(ctx) }}
					err = w.Work(ctx, &river.Job[stepDelivery]{})
				case "notification":
					w := notificationWorker{deliver: func(ctx context.Context, _ ports.DispatchRef) (time.Duration, error) {
						return 0, interrupted(ctx)
					}}
					err = w.Work(ctx, &river.Job[notificationDelivery]{})
				case "periodic":
					w := periodicWorker[webhookProcess]{run: interrupted}
					err = w.Work(ctx, &river.Job[webhookProcess]{})
				}
				var snooze *river.JobSnoozeError
				if called == canceledBeforeStart || !errors.As(err, &snooze) || snooze.Duration != 0 {
					t.Fatalf("called=%t, interrupted job returned %v", called, err)
				}
			})
		}
	}
}
