package bootstrap

import (
	"context"
	"errors"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/trust"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

// reclaimTarget reports whether a step in the reclaim band proposes to retire
// an instance, which is the only work that band may carry.
func reclaimTarget(evidence postgres.ManagedStepEvidence) bool {
	if !evidence.Reclaim || evidence.Stage != postgres.StagePrepare {
		return false
	}
	proposed, err := proposedRetirement(evidence.Input)
	return err == nil && proposed.Revision != (work.ID{})
}

// reclaiming gathers the signer's own evidence for retiring a failed candidate
// an earlier operation left on the slot (failed-candidate follow-up ruling R-4).
func (s workEvidenceStore) reclaiming(ctx context.Context, tx *postgres.SigningStepTx, evidence postgres.ManagedStepEvidence,
	publicKey [32]byte) (retiredInstance, error) {
	if !reclaimTarget(evidence) {
		return retiredInstance{}, trust.ErrDenied
	}
	candidate, err := proposedRetirement(evidence.Input)
	if err != nil {
		return retiredInstance{}, trust.ErrDenied
	}
	records, err := tx.InstanceHistory(ctx, evidence)
	if err != nil {
		return retiredInstance{}, err
	}
	history, err := s.instanceEvents(ctx, tx, evidence, records)
	if err != nil {
		return retiredInstance{}, err
	}
	creator, ok := instanceCreator(history, candidate)
	if !ok || creator == work.ID(evidence.Lease.Key.OperationID) {
		return retiredInstance{}, trust.ErrDenied
	}
	shifts, err := approvedRouteSet(ctx, tx, evidence)
	if err != nil {
		return retiredInstance{}, err
	}
	if err := tx.LockDiscardRoutes(ctx, shifts); err != nil {
		return retiredInstance{}, err
	}
	routes, err := s.routeEvidence(ctx, tx, evidence, shifts, creator)
	if err != nil {
		return retiredInstance{}, err
	}
	phase, err := tx.OperationPhase(ctx, creator)
	if errors.Is(err, postgres.ErrNotFound) {
		return retiredInstance{}, trust.ErrDenied
	}
	if err != nil {
		return retiredInstance{}, err
	}
	retired, ok := reclaimEvidence(evidence, candidate, history, creator, model.OperationPhase(phase), len(shifts) != 0, routes)
	if !ok {
		return retiredInstance{}, trust.ErrDenied
	}
	return retired, nil
}

// instanceCreator names the one operation whose signed work started the
// instance and completed. A second operation that started it makes the
// instance's history ambiguous, so none is named.
func instanceCreator(history []instanceEvent, candidate retiredInstance) (work.ID, bool) {
	var creator work.ID
	for _, event := range history {
		if event.Retire || event.Malformed || event.Instance != candidate || !event.Completed {
			continue
		}
		if creator != (work.ID{}) && creator != event.Operation {
			return work.ID{}, false
		}
		creator = event.Operation
	}
	return creator, creator != (work.ID{})
}

// reclaimEvidence decides whether a rollout may retire an instance an earlier
// operation started and failed to retire. Every fact comes from a receipt the
// workload node signed, from route work the signer signed, or from the state of
// the operations. The worker's retained list only proposes the instance.
//
//   - S-1 the creating operation's start of the instance completed, with or
//     without a failure code, and no verified retirement of it follows.
//   - S-2 no other operation's signed work may have started the instance
//     without a later verified retirement.
//   - S-3 no signed route work names the instance and none is open.
//   - S-4 the creating operation ended without success. It can no longer shift
//     the instance. A partially applied one shifted another target, so it
//     counts only for a service whose routes were checked.
//   - S-5 the retirement fence follows the start (checked with the receipts).
func reclaimEvidence(step postgres.ManagedStepEvidence, candidate retiredInstance, history []instanceEvent, creator work.ID,
	phase model.OperationPhase, routed bool, routes postgres.DiscardRouteRecord) (retiredInstance, bool) {
	if candidate.Revision == (work.ID{}) || routes.Pending || routes.Server == (work.ID{}) || creator == (work.ID{}) {
		return retiredInstance{}, false
	}
	switch phase {
	case model.OperationFailed, model.OperationCancelled:
	case model.OperationPartiallyApplied:
		if !routed {
			return retiredInstance{}, false
		}
	case model.OperationQueued, model.OperationResolve, model.OperationBuild, model.OperationPublish,
		model.OperationPrepare, model.OperationVerify, model.OperationShift, model.OperationDrain,
		model.OperationRetryWait, model.OperationCancelling, model.OperationSucceeded, model.OperationHeld:
		return retiredInstance{}, false
	default:
		return retiredInstance{}, false
	}
	started := false
	for _, event := range history {
		switch {
		case event.Operation == creator && !event.Retire && event.Instance == candidate && event.Completed:
			started = true
		case event.Retire && event.Verified && event.Instance == candidate && started:
			// The instance is already gone, and nothing is left to retire.
			return retiredInstance{}, false
		}
	}
	if !started || servedBefore(history, creator, candidate) || routesName(routes, candidate.Revision, step.Target) {
		return retiredInstance{}, false
	}
	return candidate, true
}
