package recovery_test

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/recovery"
)

func TestDailyPolicyUsesIndependentVerifiedCheckpoint(t *testing.T) {
	policy := recovery.BackupPolicy{}
	_, missing, err := policy.Due(now, time.Time{})
	requireError(t, err, recovery.ErrCheckpointDestination)
	if !missing {
		t.Fatal("missing DR evidence was not reported")
	}
	policy.Evaluation = true
	due, missing, err := policy.Due(now, time.Time{})
	must(t, err)
	if !due || !missing {
		t.Fatal("evaluation policy did not schedule backup with the DR evidence flag")
	}

	policy = recovery.BackupPolicy{CheckpointConfigured: true, CheckpointVerified: true}
	_, _, err = policy.Due(now, time.Time{})
	requireError(t, err, recovery.ErrSharedDestination)
	policy.CheckpointSeparate = true
	for _, elapsed := range []time.Duration{23 * time.Hour, recovery.BackupInterval} {
		due, missing, err = policy.Due(now, now.Add(-elapsed))
		must(t, err)
		if due != (elapsed >= recovery.BackupInterval) || missing {
			t.Fatalf("daily policy at %s: due=%v missing=%v", elapsed, due, missing)
		}
	}
}

func TestDailyScheduleSlotBoundaries(t *testing.T) {
	policy := recovery.BackupPolicy{CheckpointConfigured: true, CheckpointVerified: true, CheckpointSeparate: true}
	success := now.Add(-48 * time.Hour)
	history := recovery.BackupHistory{Anchor: success.Add(-time.Hour), LastSuccess: success}
	for _, test := range []struct {
		name    string
		elapsed time.Duration
		due     bool
		slot    time.Duration
	}{
		{"23 hours after success", 23 * time.Hour, false, 0},
		{"one microsecond before the interval", recovery.BackupInterval - time.Microsecond, false, 0},
		{"24 hours after success", recovery.BackupInterval, true, recovery.BackupInterval},
		{"inside the first retry window", recovery.BackupInterval + 59*time.Minute, true, recovery.BackupInterval},
		{"second retry window", recovery.BackupInterval + recovery.BackupRetryInterval, true, recovery.BackupInterval + recovery.BackupRetryInterval},
		{"after a long outage", 4*recovery.BackupInterval + 90*time.Minute, true, 4*recovery.BackupInterval + time.Hour},
	} {
		t.Run(test.name, func(t *testing.T) {
			slot, due, missing, err := policy.Slot(success.Add(test.elapsed), history)
			must(t, err)
			if due != test.due || missing {
				t.Fatalf("due=%v missing=%v", due, missing)
			}
			if due && !slot.Equal(success.Add(test.slot)) {
				t.Fatalf("slot=%s want %s", slot, success.Add(test.slot))
			}
			if !due && !slot.IsZero() {
				t.Fatalf("a slot was returned without a due backup: %s", slot)
			}
		})
	}
}

func TestDailyScheduleSlotWithoutSuccess(t *testing.T) {
	policy := recovery.BackupPolicy{Evaluation: true}
	created := now.Add(-recovery.BackupInterval + time.Hour)
	history := recovery.BackupHistory{Anchor: created}
	// A new policy is first due one interval after it was approved.
	for _, at := range []time.Time{now, created.Add(recovery.BackupInterval - time.Microsecond)} {
		slot, due, _, err := policy.Slot(at, history)
		must(t, err)
		if due || !slot.IsZero() || history.Pending(at) {
			t.Fatalf("policy without success at %s: slot=%s due=%v", at, slot, due)
		}
	}
	first := created.Add(recovery.BackupInterval)
	slot, due, missing, err := policy.Slot(first, history)
	must(t, err)
	if !due || !missing || !slot.Equal(first) || !history.Pending(first) {
		t.Fatalf("first backup: slot=%s due=%v missing=%v", slot, due, missing)
	}
	slot, due, _, err = policy.Slot(first.Add(time.Hour+time.Minute), history)
	must(t, err)
	if !due || !slot.Equal(first.Add(recovery.BackupRetryInterval)) {
		t.Fatalf("retry after a failed first backup: slot=%s due=%v", slot, due)
	}
	// A manual backup replaces the policy creation as the reference.
	history.LastSuccess = first.Add(-time.Hour)
	if slot, due, _, _ := policy.Slot(first, history); due || !slot.IsZero() || history.Pending(first) {
		t.Fatalf("manual backup did not move the schedule: slot=%s due=%v", slot, due)
	}
	// Without any reference the backup is due at the reading.
	slot, due, _, err = policy.Slot(now, recovery.BackupHistory{})
	must(t, err)
	if !due || !slot.Equal(now) || !(recovery.BackupHistory{}).Pending(now) {
		t.Fatalf("missing reference: slot=%s due=%v", slot, due)
	}
}

func TestDailyScheduleWaitsForRunningBackupAndEvidence(t *testing.T) {
	policy := recovery.BackupPolicy{CheckpointConfigured: true, CheckpointVerified: true, CheckpointSeparate: true}
	running := recovery.BackupHistory{Anchor: now.Add(-48 * time.Hour), InFlight: true}
	slot, due, _, err := policy.Slot(now, running)
	must(t, err)
	if due || !slot.IsZero() || running.Pending(now) {
		t.Fatalf("a second attempt was scheduled while one was running: %s", slot)
	}
	waiting := recovery.BackupHistory{Anchor: now.Add(-48 * time.Hour)}
	unverified := recovery.BackupPolicy{CheckpointConfigured: true, CheckpointSeparate: true}
	_, due, missing, err := unverified.Slot(now, waiting)
	requireError(t, err, recovery.ErrCheckpointDestination)
	if due || !missing || !waiting.Pending(now) {
		t.Fatalf("standard policy without verified checkpoint: due=%v missing=%v", due, missing)
	}
}
