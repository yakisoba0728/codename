package recovery

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// ErrRehearsal rejects a rehearsal that would not restore into a separate new target.
var ErrRehearsal = errors.New("invalid restore rehearsal")

// RehearsalTarget restores one backup into an isolated new target, verifies
// it there, and removes everything the rehearsal created.
type RehearsalTarget interface {
	Restore(context.Context) error
	Reclaim(context.Context) error
}

// Rehearsal is the record of one manual restore rehearsal (F-BAK-008).
// Failure keeps only the error category, never the cause text.
type Rehearsal struct {
	Artifact          work.Digest
	Source, Target    work.ID
	Started, Finished time.Time
	Verified          bool
	Reclaimed         bool
	Failure           errcode.Code
	ReclaimFailure    errcode.Code
}

// Rehearse restores into target and always reclaims it, even when the
// restore failed or ctx was canceled.
func Rehearse(ctx context.Context, now func() time.Time, artifact work.Digest, source, target work.ID,
	run RehearsalTarget) (Rehearsal, error) {
	if now == nil || run == nil || artifact == (work.Digest{}) || source == (work.ID{}) || target == (work.ID{}) || source == target {
		return Rehearsal{}, ErrRehearsal
	}
	record := Rehearsal{Artifact: artifact, Source: source, Target: target, Started: now().UTC()}
	restoreErr := run.Restore(ctx)
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	reclaimErr := run.Reclaim(cleanup)
	record.Finished = now().UTC()
	record.Verified = restoreErr == nil
	record.Reclaimed = reclaimErr == nil
	if restoreErr != nil {
		record.Failure = errcode.Of(restoreErr)
	}
	if reclaimErr != nil {
		record.ReclaimFailure = errcode.Of(reclaimErr)
	}
	return record, errors.Join(restoreErr, reclaimErr)
}

// RehearsalStatus is what a backup shows about its rehearsals: the last
// verified restore and the newest failure after it.
type RehearsalStatus struct {
	LastVerified *time.Time
	LastFailure  *Rehearsal
	// Unreclaimed lists rehearsal targets whose cleanup failed and must be retried.
	Unreclaimed []work.ID
}

func (s RehearsalStatus) Record(r Rehearsal) RehearsalStatus {
	// A started rehearsal has neither a verification outcome nor an
	// outstanding cleanup. History can arrive newest first or be replayed.
	if r.Finished.IsZero() {
		return s
	}
	if r.Verified {
		finished := r.Finished
		if s.LastVerified == nil || finished.After(*s.LastVerified) {
			s.LastVerified = &finished
			if s.LastFailure != nil && !s.LastFailure.Finished.After(finished) {
				s.LastFailure = nil
			}
		}
	} else if (s.LastVerified == nil || r.Finished.After(*s.LastVerified)) &&
		(s.LastFailure == nil || r.Finished.After(s.LastFailure.Finished)) {
		failed := r
		s.LastFailure = &failed
	}
	if !r.Reclaimed && r.Target != (work.ID{}) && !slices.Contains(s.Unreclaimed, r.Target) {
		s.Unreclaimed = append(slices.Clone(s.Unreclaimed), r.Target)
	}
	return s
}
