package recovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

type rehearsalRun struct {
	restoreErr, reclaimErr error
	reclaimed              bool
	reclaimCanceled        bool
}

func (r *rehearsalRun) Restore(context.Context) error { return r.restoreErr }

func (r *rehearsalRun) Reclaim(ctx context.Context) error {
	r.reclaimed = true
	r.reclaimCanceled = ctx.Err() != nil
	return r.reclaimErr
}

func stepClock(start time.Time) func() time.Time {
	at := start
	return func() time.Time {
		at = at.Add(time.Minute)
		return at
	}
}

func TestRehearsalStatusKeepsNewestFailureAndDistinctCleanupTargets(t *testing.T) {
	base := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	latest := Rehearsal{Target: work.ID{3}, Finished: base.Add(3 * time.Hour)}
	older := Rehearsal{Target: work.ID{2}, Finished: base.Add(time.Hour), Reclaimed: true}
	passed := Rehearsal{Target: work.ID{1}, Finished: base.Add(2 * time.Hour), Verified: true, Reclaimed: true}
	pending := Rehearsal{Target: work.ID{4}, Started: base.Add(4 * time.Hour)}
	status := RehearsalStatus{}.Record(latest).Record(older).Record(latest).Record(passed).Record(pending)
	if status.LastVerified == nil || !status.LastVerified.Equal(passed.Finished) ||
		status.LastFailure == nil || status.LastFailure.Target != latest.Target ||
		len(status.Unreclaimed) != 1 || status.Unreclaimed[0] != latest.Target {
		t.Fatalf("out-of-order history = %+v", status)
	}
	if got := (RehearsalStatus{}).Record(latest).Record(older); got.LastFailure == nil || got.LastFailure.Target != latest.Target {
		t.Fatalf("an older failure replaced the newest one: %+v", got)
	}
}

func TestRehearseAlwaysReclaimsAndRecordsCategories(t *testing.T) {
	base := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	artifact, source, target := work.Digest{1}, work.ID{2}, work.ID{3}
	if _, err := Rehearse(t.Context(), stepClock(base), artifact, source, source, &rehearsalRun{}); !errors.Is(err, ErrRehearsal) {
		t.Fatalf("in-place rehearsal err = %v", err)
	}

	ok := &rehearsalRun{}
	passed, err := Rehearse(t.Context(), stepClock(base), artifact, source, target, ok)
	if err != nil || !passed.Verified || !passed.Reclaimed || !ok.reclaimed || passed.Failure != "" ||
		!passed.Finished.After(passed.Started) {
		t.Fatalf("passed rehearsal = %+v, err %v", passed, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	broken := &rehearsalRun{restoreErr: errcode.New(errcode.RUN002, errors.New("uid 0 != 999")), reclaimErr: errcode.WORK002}
	failed, err := Rehearse(ctx, stepClock(base.Add(time.Hour)), artifact, source, work.ID{4}, broken)
	if !errors.Is(err, errcode.RUN002) || !errors.Is(err, errcode.WORK002) || failed.Verified || failed.Reclaimed ||
		failed.Failure != errcode.RUN002 || failed.ReclaimFailure != errcode.WORK002 || broken.reclaimCanceled {
		t.Fatalf("failed rehearsal = %+v, err %v, reclaim canceled %t", failed, err, broken.reclaimCanceled)
	}

	status := RehearsalStatus{}.Record(passed).Record(failed)
	if status.LastVerified == nil || !status.LastVerified.Equal(passed.Finished) || status.LastFailure == nil ||
		status.LastFailure.Target != failed.Target || len(status.Unreclaimed) != 1 || status.Unreclaimed[0] != failed.Target {
		t.Fatalf("status after failure = %+v", status)
	}
	later := passed
	later.Finished = failed.Finished.Add(time.Minute)
	status = status.Record(later)
	if !status.LastVerified.Equal(later.Finished) || status.LastFailure != nil || len(status.Unreclaimed) != 1 {
		t.Fatalf("status after a newer verification = %+v", status)
	}
	if stale := status.Record(failed); stale.LastFailure != nil {
		t.Fatalf("an older failure replaced a newer verification: %+v", stale)
	}
}
