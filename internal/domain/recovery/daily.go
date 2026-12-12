package recovery

import (
	"errors"
	"time"
)

const (
	BackupInterval = 24 * time.Hour
	// BackupRetryInterval is the grid of due slots after the first due time.
	BackupRetryInterval = time.Hour
)

var (
	ErrCheckpointDestination = errors.New("independent recovery checkpoint destination must be verified")
	ErrSharedDestination     = errors.New("backup and recovery checkpoint destinations must use separate storage and credentials")
)

type BackupPolicy struct {
	Evaluation                                                   bool
	CheckpointConfigured, CheckpointVerified, CheckpointSeparate bool
}

// Due is evaluated by the single installation scheduler using its durable last successful backup.
func (p BackupPolicy) Due(now, lastSuccess time.Time) (due, evidenceMissing bool, err error) {
	if p.CheckpointConfigured && !p.CheckpointSeparate {
		return false, false, ErrSharedDestination
	}
	evidenceMissing = !p.CheckpointConfigured || !p.CheckpointVerified
	if evidenceMissing && !p.Evaluation {
		return false, true, ErrCheckpointDestination
	}
	return lastSuccess.IsZero() || now.Sub(lastSuccess) >= BackupInterval, evidenceMissing, nil
}

// BackupHistory is the durable state of one policy. Without a successful
// backup, the policy creation time (Anchor) is the reference.
type BackupHistory struct {
	Anchor, LastSuccess time.Time
	InFlight            bool
}

func (h BackupHistory) reference() time.Time {
	if h.LastSuccess.IsZero() {
		return h.Anchor
	}
	return h.LastSuccess
}

// Pending reports a due backup without evaluating recovery evidence.
func (h BackupHistory) Pending(now time.Time) bool {
	reference := h.reference()
	return !h.InFlight && (reference.IsZero() || now.Sub(reference) >= BackupInterval)
}

// Slot identifies the attempt due at now. Schedulers reading the same history
// compute the same slot, so a unique (policy, slot) record admits one attempt.
// A failed or held attempt is retried at the next slot, and a long outage
// produces one attempt instead of one per missed slot.
func (p BackupPolicy) Slot(now time.Time, history BackupHistory) (slot time.Time, due, evidenceMissing bool, err error) {
	reference := history.reference()
	due, evidenceMissing, err = p.Due(now, reference)
	if err != nil || !due || history.InFlight {
		return time.Time{}, false, evidenceMissing, err
	}
	if reference.IsZero() {
		return now, true, evidenceMissing, nil
	}
	first := reference.Add(BackupInterval)
	return first.Add(now.Sub(first) / BackupRetryInterval * BackupRetryInterval), true, evidenceMissing, nil
}
