package bootstrap

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"slices"
	"time"

	dockerexec "github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/platform/backupstream"
)

func scheduleDay(at time.Time) string {
	return at.UTC().Format(time.DateOnly)
}

func (r *scheduleRecord) due(now time.Time) bool {
	day := scheduleDay(now)
	return now.UTC().Format("15:04") >= r.Plan.At && r.Skipped != day && (r.Latest == nil || scheduleDay(r.Latest.Created) < day)
}

func (j *scheduledBackup) run(ctx context.Context, output io.Writer, skip string) error {
	now := j.runtime.now().UTC()
	r := &j.record
	if now.Before(r.ApprovedAt) || now.Before(r.Attempt) || now.Before(r.Active) {
		return errScheduleClock
	}
	if skip != "" && (r.Active.IsZero() || skip != scheduleDay(r.Active)) {
		return errScheduleReview
	}
	// Recheck the enrolled owner, trust, applied revision, generation, fence,
	// image and writer even when the only remaining work is an old upload.
	live, err := j.runtime.review(ctx, r.Plan.command())
	if err != nil || live.digest() != r.Plan.Capture.digest() {
		return j.failure(output, now, "review-required", errLocalConfirmation)
	}
	r.Reason = ""
	if !r.Active.IsZero() {
		if err := j.reconcile(ctx, skip); err != nil {
			return j.failure(output, now, "attention", err)
		}
	}
	if !r.due(now) && len(r.Pending) == 0 {
		return j.waiting(output)
	}
	r.Attempt = now
	if r.due(now) && len(r.Pending) < maxPending {
		if err := j.capture(ctx, now); err != nil {
			return j.captureFailed(ctx, output, now, err)
		}
	}
	if len(r.Pending) != 0 {
		if err := j.deliver(ctx); err != nil {
			return j.failure(output, now, "upload-failed", err)
		}
	}
	return j.report(output, r.Phase, nil)
}

func (j *scheduledBackup) captureFailed(ctx context.Context, output io.Writer, now time.Time, err error) error {
	phase := "capture-failed"
	switch {
	case errors.Is(err, errScheduleReview):
		phase = "attention"
	case errors.Is(err, errLocalConfirmation), errors.Is(err, errLocalTarget):
		phase = "review-required"
	case len(j.record.Pending) > 0 && j.record.Active.IsZero() && ctx.Err() == nil && !errors.Is(err, errSchedule):
		// A transient dump failure must not strand yesterday's ciphertext.
		if transferErr := j.deliver(ctx); transferErr != nil {
			phase = "capture-and-upload-failed"
			err = errors.Join(err, transferErr)
		}
	}
	return j.failure(output, now, phase, err)
}

func (j *scheduledBackup) waiting(output io.Writer) error {
	r := &j.record
	if r.Phase == "review-required" || r.Phase == "capture-failed" {
		r.Phase = "waiting"
		if err := j.save(false); err != nil {
			return err
		}
	}
	return j.report(output, "not-due", nil)
}

func (j *scheduledBackup) failure(output io.Writer, now time.Time, phase string, problem error) error {
	j.record.Attempt, j.record.Phase = now, phase
	j.record.Reason = scheduleFailure(problem)
	if err := j.save(false); err != nil {
		return err
	}
	return j.report(output, "failed", problem)
}

func (j *scheduledBackup) capture(ctx context.Context, now time.Time) error {
	var out bytes.Buffer
	r := &j.record
	cmd := r.Plan.command()
	cmd.output = &out
	// Commit intent while the existing writer lock is held and before the
	// daily check. A crash after publishing the receipt is recoverable even
	// on a later UTC day, without dumping again or losing the upload.
	cmd.beforeDaily = func(start time.Time) error {
		if scheduleDay(start) != scheduleDay(now) || !r.due(start) {
			return errScheduleClock
		}
		r.Active, r.Phase = start.UTC(), "capturing"
		return j.save(false)
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	err := j.runtime.capture(ctx, cmd)
	var result backupResult
	decoded := json.Unmarshal(out.Bytes(), &result, json.RejectUnknownMembers(true)) == nil
	if err != nil {
		if decoded || errors.Is(err, dockerexec.ErrWritersHeld) || errors.Is(err, errLocalIntegrity) {
			if _, ok := backupstream.ParseDigest(result.ID); ok {
				r.IncompleteID = result.ID
			}
			return errScheduleReview
		}
		// A failed dump with no committed ciphertext can retry on the next tick.
		r.Active = time.Time{}
		return err
	}
	if !decoded || r.Active.IsZero() {
		return errScheduleReview
	}
	return j.acceptCapture(result)
}

func (j *scheduledBackup) acceptCapture(result backupResult) error {
	r := &j.record
	if _, ok := backupstream.ParseDigest(result.ID); !ok || result.Size <= 0 || result.Size > r.Plan.Capture.MaxBytes ||
		result.Status != "created" && result.Status != "already-captured" ||
		result.Status == "created" && result.Source == nil ||
		scheduleDay(result.Created) != scheduleDay(r.Active) ||
		result.Source != nil && *result.Source != r.Plan.Capture.Applied {
		return errScheduleReview
	}
	archive := scheduleArchive{ID: result.ID, Created: result.Created.UTC(), Size: result.Size}
	r.Active, r.IncompleteID, r.Latest = time.Time{}, "", &archive
	if r.Plan.Destination == nil {
		r.Success = &scheduleSuccess{scheduleArchive: archive, Completed: j.runtime.now().UTC()}
		r.Phase = "succeeded"
	} else {
		r.Pending = append(r.Pending, archive)
		r.Phase = "upload-pending"
	}
	return j.save(false)
}

func (j *scheduledBackup) reconcile(ctx context.Context, skip string) error {
	r := &j.record
	local := r.Plan.Capture
	if !privateBackupDir(local.Directory) {
		return errLocalArchive
	}
	root, err := os.OpenRoot(local.Directory)
	if err != nil {
		return errLocalArchive
	}
	defer func() { _ = root.Close() }()
	objects := &backupstream.DirectoryObjects{Root: root}
	archive, err := backupstream.NewArchive(objects, local.Directory, local.MaxBytes)
	if err != nil {
		return errLocalArchive
	}
	b := localBackup{keys: j.keys, objects: objects, archive: archive}
	result, err := b.existingDaily(ctx, local, r.Active)
	if err != nil {
		return err
	}
	if result != nil {
		// A verified receipt always wins, even if the operator expected a gap.
		return j.acceptCapture(*result)
	}
	if skip != scheduleDay(r.Active) {
		return errScheduleReview
	}
	// Operator confirmed inspection of an interrupted capture without a
	// receipt. Leave any data alone, never count it as a successful backup,
	// and prevent a second interruption of this writer on the same day.
	r.Skipped, r.SkippedID = skip, r.IncompleteID
	r.Active, r.IncompleteID, r.Phase = time.Time{}, "", "skipped-incomplete"
	return j.save(false)
}

// Always try the newest capture. Rotate through older pending entries so
// even several conflicting objects cannot starve everything behind them.
func (r *scheduleRecord) uploadBatch() []scheduleArchive {
	last := len(r.Pending) - 1
	batch := []scheduleArchive{r.Pending[last]}
	older := r.Pending[:last]
	start := max(0, slices.IndexFunc(older, func(p scheduleArchive) bool { return p.ID == r.RetryFrom }))
	r.RetryFrom = ""
	for n := 0; n < min(3, last); n++ {
		batch = append(batch, older[(start+n)%last])
	}
	if last > 3 {
		r.RetryFrom = older[(start+3)%last].ID
	}
	return batch
}

// Acknowledgments are persisted one by one, never before remote readback.
func (j *scheduledBackup) deliver(ctx context.Context) error {
	r := &j.record
	destination, err := j.runtime.inspect(ctx, r.Plan, j.keys)
	if err != nil || destination.Digest() != r.Plan.Destination.Digest() {
		return errScheduleRemote
	}
	r.Phase = "uploading"
	batch := r.uploadBatch()
	if err := j.save(false); err != nil {
		return err
	}
	var failure error
	for _, item := range batch {
		if err := j.runtime.upload(ctx, r.Plan, item); err != nil {
			failure = err
			continue
		}
		r.Pending = slices.DeleteFunc(r.Pending, func(p scheduleArchive) bool { return p.ID == item.ID })
		if r.Success == nil || item.Created.After(r.Success.Created) {
			r.Success = &scheduleSuccess{scheduleArchive: item, Completed: j.runtime.now().UTC()}
		}
		r.Phase = "upload-pending"
		if len(r.Pending) == 0 {
			r.Phase = "succeeded"
		}
		if err := j.save(false); err != nil {
			return err
		}
	}
	return failure
}
