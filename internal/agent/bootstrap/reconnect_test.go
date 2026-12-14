package bootstrap

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/agent/session"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

// R4: a node whose session the CP ended as unavailable connects again after
// a pause, so it sends its unacknowledged receipts on the next session; a
// refusal or a local failure still ends the node's session at once.
func TestNodeReconnectsOnlyAfterAnUnavailableEnd(t *testing.T) {
	policy := reconnectPolicy{first: time.Millisecond, max: 4 * time.Millisecond, settled: time.Hour}
	unavailable := session.EndedByStream(agentwire.Unavailable())
	refused := session.EndedByStream(agentwire.Denied())
	local := errors.New("journal closed")
	for _, c := range []struct {
		name  string
		ends  []error
		calls int
		want  error
	}{
		{"unavailable then closed", []error{unavailable, unavailable, nil}, 3, nil},
		{"unavailable then refused", []error{unavailable, refused}, 2, refused},
		{"refused", []error{refused}, 1, refused},
		{"local failure", []error{local}, 1, local},
	} {
		t.Run(c.name, func(t *testing.T) {
			var attempts []int
			err := policy.run(t.Context(), func(_ context.Context, attempt int) error {
				attempts = append(attempts, attempt)
				return c.ends[len(attempts)-1]
			})
			if !errors.Is(err, c.want) || err != nil && c.want == nil || len(attempts) != c.calls {
				t.Fatalf("sessions %v ended with %v, want %d sessions and %v", attempts, err, c.calls, c.want)
			}
			for i, attempt := range attempts {
				if attempt != i {
					t.Fatalf("attempts %v; a reconnect reads the installed certificate", attempts)
				}
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	err := reconnectPolicy{first: time.Hour, max: time.Hour}.run(ctx, func(context.Context, int) error {
		calls++
		cancel()
		return unavailable
	})
	if calls != 1 || err == nil {
		t.Fatalf("a stopped node connected %d times and ended with %v", calls, err)
	}
}

func recordingPolicy(first, max, settled time.Duration, waits *[]time.Duration) reconnectPolicy {
	return reconnectPolicy{first: first, max: max, settled: settled, jitter: func(d time.Duration) time.Duration {
		*waits = append(*waits, d)
		return d
	}}
}

func TestBackoffDoublesToMaxAndStartsOverAfterASettledAttempt(t *testing.T) {
	var waits []time.Duration
	b := backoff{policy: recordingPolicy(time.Millisecond, 30*time.Millisecond, time.Hour, &waits)}
	for range 8 {
		b.next(time.Now())
	}
	b.policy.settled = time.Minute
	b.next(time.Now().Add(-time.Hour))
	b.next(time.Now())
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30, 30, 1, 2}
	for i, w := range want {
		if waits[i] != w*time.Millisecond {
			t.Fatalf("waits %v, want %v ms", waits, want)
		}
	}
}

func TestEqualJitterStaysInTheUpperHalf(t *testing.T) {
	for _, d := range []time.Duration{0, 1, 7, time.Millisecond, time.Second, 30 * time.Second} {
		seen := map[time.Duration]bool{}
		for range 1000 {
			got := equalJitter(d)
			if got < d/2 || got > d {
				t.Fatalf("equalJitter(%v) = %v, outside [%v, %v]", d, got, d/2, d)
			}
			seen[got] = true
		}
		if d >= time.Millisecond && len(seen) < 100 {
			t.Fatalf("equalJitter(%v) gave %d distinct waits in 1000 samples", d, len(seen))
		}
	}
}

// Every outer loop (session.go and edge_session.go) runs through loop: a
// retryable end is tried again after growing pauses, a fatal one returns at once.
func TestLoopBacksOffRetryableEndsAndReturnsFatalOnes(t *testing.T) {
	for _, fatal := range []error{session.ErrDiverged, errcode.AGENT001, errors.New("bind refused")} {
		t.Run(fatal.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var waits []time.Duration
				policy := recordingPolicy(time.Second, 4*time.Second, time.Hour, &waits)
				var gaps []time.Duration
				last := time.Now()
				err := policy.loop(t.Context(), func() (time.Duration, error) {
					gaps = append(gaps, time.Since(last))
					last = time.Now()
					if len(gaps) == 4 {
						return 0, fatal
					}
					return 0, nil
				})
				want := []time.Duration{0, time.Second, 2 * time.Second, 4 * time.Second}
				if !errors.Is(err, fatal) || !slices.Equal(gaps, want) || !slices.Equal(waits, want[1:]) {
					t.Fatalf("gaps %v, waits %v, error %v; want gaps %v and %v", gaps, waits, err, want, fatal)
				}
			})
		})
	}
}

func TestLoopReturnsAFatalFirstAttemptWithoutWaiting(t *testing.T) {
	var waits []time.Duration
	err := recordingPolicy(time.Hour, time.Hour, time.Hour, &waits).loop(t.Context(), func() (time.Duration, error) {
		return 0, session.ErrDiverged
	})
	if !errors.Is(err, session.ErrDiverged) || len(waits) != 0 {
		t.Fatalf("a fatal first attempt waited %v and ended with %v", waits, err)
	}
}

func TestLoopWaitsAtLeastTheFloorAndStopsWithItsContext(t *testing.T) {
	var waits []time.Duration
	policy := recordingPolicy(time.Millisecond, time.Millisecond, time.Hour, &waits)
	var calls []time.Time
	err := policy.loop(t.Context(), func() (time.Duration, error) {
		calls = append(calls, time.Now())
		if len(calls) == 2 {
			return 0, session.ErrDiverged
		}
		return 20 * time.Millisecond, nil
	})
	if !errors.Is(err, session.ErrDiverged) || calls[1].Sub(calls[0]) < 20*time.Millisecond {
		t.Fatalf("gap %v, error %v; the floor must outlast the backoff step", calls[1].Sub(calls[0]), err)
	}
	if returnPendingFloor(errReturnPending) != 5*time.Second || returnPendingFloor(errors.New("x")) != 0 {
		t.Fatal("only a pending return raises the pause floor to 5 s")
	}
	ctx, cancel := context.WithCancel(t.Context())
	n := 0
	err = reconnectPolicy{first: time.Hour, max: time.Hour, settled: time.Hour}.loop(ctx, func() (time.Duration, error) {
		n++
		cancel()
		return 0, nil
	})
	if err != nil || n != 1 {
		t.Fatalf("a stopped loop ran %d attempts and ended with %v", n, err)
	}
}

func TestReplacementBacksOffWithJitterAfterTheFirstImmediateRetry(t *testing.T) {
	var waits []time.Duration
	policy := recordingPolicy(time.Millisecond, 4*time.Millisecond, time.Hour, &waits)
	var mu sync.Mutex
	calls := 0
	want := errors.New("candidate failed")
	_, err := policy.replacement(t.Context(), func() (*renewalConnection, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 5 {
			return nil, session.ErrDiverged
		}
		return nil, want
	})
	if !errors.Is(err, session.ErrDiverged) || len(waits) != 3 || waits[0] != time.Millisecond || waits[2] != 4*time.Millisecond {
		t.Fatalf("waits %v, error %v; the first retry is immediate, then 1, 2, 4 ms", waits, err)
	}
}
