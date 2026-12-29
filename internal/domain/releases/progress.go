package releases

import (
	"math"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Next persists the command before it can be submitted. Redelivery uses the same token.
func (s *State) Next(operation work.ID) (Command, bool, error) {
	r := s.Run
	if r == nil || r.Plan.OperationID != operation {
		return Command{}, false, errcode.AGENT003
	}
	if r.Status != Pending {
		return Command{}, false, nil
	}
	if r.Current != nil {
		return *r.Current, true, nil
	}
	deployment := r.Plan.Deployments[r.PlacementIndex]
	target := deployment.Targets[r.TargetIndex]
	prior := s.Placements[deployment.PlacementID].Targets[target.Ref.TargetID]
	phase, sequence, err := r.nextPosition(target)
	if err != nil {
		return Command{}, false, err
	}
	previous, previousOrdinal := prior.Serving, prior.AppliedOrdinal
	if phase != Prepare && !target.Removed {
		previous, previousOrdinal = r.Previous, r.PreviousOrdinal
	}
	var ordinal uint64
	if r.Plan.Restart {
		ordinal = r.RestartOrdinals[deployment.PlacementID]
	} else if previous == deployment.Revision {
		ordinal = previousOrdinal
	} else if previous == (Revision{}) && target.Ref.Kind == work.RuntimeDocker {
		// On scale-up a new slot joins the instance approved for the
		// placement. Existing slots always keep their own applied ordinal.
		ordinal = deployment.RestartOrdinal
	}
	ref := work.ResourceRef{ID: target.ResourceID, Generation: r.Plan.Generation, Fence: r.Plan.Fence}
	command := Command{
		Token: Token{OperationID: operation, Sequence: sequence,
			Target: target.Ref, Resource: ref, Phase: phase},
		PlacementID: deployment.PlacementID, Desired: deployment.Revision, Previous: previous, Exclusive: target.Exclusive,
		Restart: r.Plan.Restart, Ordinal: ordinal, PreviousOrdinal: previousOrdinal, Remove: target.Removed,
		InitialDrain: r.Plan.Stop && len(r.Results) == 0,
	}
	if reclaim, step, ok := s.nextReclaim(phase, sequence); ok {
		// The reclaim takes the Prepare's identity, so the approval that binds
		// the target binds it too, and leaves the Prepare itself unissued.
		command.Token.Sequence, command.Retiring, command.Discard, command.Reclaim = step+1, reclaim.Revision, true, true
		if reclaim.RestartOrdinal != nil {
			command.ReclaimOrdinal = *reclaim.RestartOrdinal
		}
		r.Current = &command
		return command, true, nil
	}
	if phase == Restore {
		command.Ordinal, command.PreviousOrdinal = previousOrdinal, ordinal
	}
	if phase == Prepare {
		r.Previous, r.PreviousOrdinal = previous, previousOrdinal
	}
	r.setRetiring(&command, previous)
	r.Current = &command
	return command, true, nil
}

// nextReclaim finds the retained instance an earlier failed run left on the
// target about to be prepared, which this rollout retires first. Only a failed
// candidate no instance serves qualifies, and an element without a restart
// ordinal has no instance to name on Docker. A rollout takes at most
// DockerReclaimPerTarget of them per target; the next rollout takes the rest.
func (s *State) nextReclaim(phase Phase, sequence work.StepNumber) (RetainedInstance, work.StepNumber, bool) {
	r := s.Run
	if phase != Prepare || sequence == 0 || r.Discarding || r.Restoring {
		return RetainedInstance{}, 0, false
	}
	deployment := r.Plan.Deployments[r.PlacementIndex]
	target := deployment.Targets[r.TargetIndex]
	kind := target.Ref.Kind
	if kind == work.RuntimeKubernetes && r.Plan.Restart {
		return RetainedInstance{}, 0, false
	}
	state := s.Placements[deployment.PlacementID].Targets[target.Ref.TargetID]
	handled := 0
	for _, done := range r.Reclaimed {
		if done.Placement == deployment.PlacementID && done.Target == target.Ref.TargetID {
			handled++
		}
	}
	step, ok := work.DockerReclaimStep(sequence-1, handled)
	if !ok {
		return RetainedInstance{}, 0, false
	}
	for _, kept := range state.Retained {
		if kept.reclaimable(kind, state, r.Plan.OperationID) && !r.reclaimed(deployment.PlacementID, target.Ref.TargetID, kept) {
			return kept, step, true
		}
	}
	return RetainedInstance{}, 0, false
}

// reclaimable reports a failed candidate of an earlier run that neither serves
// nor is the instance this run created.
func (r RetainedInstance) reclaimable(kind work.RuntimeKind, target TargetState, operation work.ID) bool {
	if !r.Candidate || r.Operation == (work.ID{}) || r.Operation == operation || !r.valid() {
		return false
	}
	if kind == work.RuntimeKubernetes {
		return r.Revision != target.Serving
	}
	return r.RestartOrdinal != nil && !r.Is(kind, target.Serving, target.AppliedOrdinal)
}

func (r *Run) reclaimed(placement, target work.ID, kept RetainedInstance) bool {
	return slices.ContainsFunc(r.Reclaimed, func(done ReclaimedInstance) bool {
		return done.Placement == placement && done.Target == target && done.Revision == kept.ID &&
			(r.Plan.Deployments[r.PlacementIndex].Targets[r.TargetIndex].Ref.Kind == work.RuntimeKubernetes || kept.RestartOrdinal != nil && done.Ordinal == *kept.RestartOrdinal)
	})
}

// CurrentTargetKind is the runtime of the target the run is at.
func (r *Run) CurrentTargetKind() work.RuntimeKind {
	if r.PlacementIndex >= len(r.Plan.Deployments) || r.TargetIndex >= len(r.Plan.Deployments[r.PlacementIndex].Targets) {
		return 0
	}
	return r.Plan.Deployments[r.PlacementIndex].Targets[r.TargetIndex].Ref.Kind
}

// Reclaiming reports that the next command retires a retained instance of an
// earlier run before its target's Prepare. Such a command is not held for a
// changed policy any more than a discard is.
func (s *State) Reclaiming() bool {
	r := s.Run
	if r == nil || r.Status != Pending {
		return false
	}
	if r.Current != nil {
		return r.Current.Reclaim
	}
	kind := r.CurrentTargetKind()
	if kind == 0 {
		return false
	}
	phase, sequence, err := r.nextPosition(r.Plan.Deployments[r.PlacementIndex].Targets[r.TargetIndex])
	if err != nil {
		return false
	}
	_, _, ok := s.nextReclaim(phase, sequence)
	return ok
}

func (r *Run) nextPosition(target Target) (Phase, work.StepNumber, error) {
	kind := target.Ref.Kind
	if len(r.Results) == 0 {
		return r.firstPosition(target)
	}
	result := r.Results[len(r.Results)-1]
	last := result.Token
	if last.Sequence == math.MaxUint32 {
		return 0, 0, errcode.WORK001
	}
	if target.Removed {
		// Keep the slot's original step number across partial scale-downs.
		if target.RemovalGap >= math.MaxUint32-last.Sequence {
			return 0, 0, errcode.WORK001
		}
		return Drain, last.Sequence + 1 + target.RemovalGap, nil
	}
	if logical, _, reclaim := work.ParseDockerReclaimStep(last.Sequence - 1); reclaim && last.Phase == Prepare {
		// The reclaims precede the Prepare they were issued for.
		return Prepare, logical + 1, nil
	}
	if r.Discarding {
		// The candidate never reached its shift. Its retirement takes the
		// target's planned Drain (Docker) or Retire (Kubernetes) step, so the
		// steps between stay unissued.
		phase, skipped := discardStep(last.Target.Kind, last.Phase)
		if skipped == 0 || last.Sequence > math.MaxUint32-skipped {
			return 0, 0, errcode.WORK001
		}
		return phase, last.Sequence + skipped, nil
	}
	phase := Prepare
	if r.Plan.Restart && last.Target.Kind == work.RuntimeKubernetes {
		if result.Effect == Failed && last.Phase == Prepare {
			phase = Restore
		}
	} else {
		phase = r.nextPhase(last, kind)
	}
	return phase, last.Sequence + 1, nil
}

func (r *Run) firstPosition(target Target) (Phase, work.StepNumber, error) {
	if r.Plan.Stop {
		if !target.Removed || target.RemovalGap == math.MaxUint32 {
			return 0, 0, errcode.WORK001
		}
		return Drain, 1 + target.RemovalGap, nil
	}
	return Prepare, 1, nil

}

// discardStep places the retirement of a candidate that failed at phase: its
// phase and the distance from the failed step. It is zero for a runtime that
// never discards.
func discardStep(kind work.RuntimeKind, failed Phase) (Phase, work.StepNumber) {
	switch {
	case kind == work.RuntimeDocker && failed == Prepare:
		return Drain, 3
	case kind == work.RuntimeDocker && failed == Verify:
		return Drain, 2
	case kind == work.RuntimeKubernetes && failed == Prepare:
		return Retire, 5
	case kind == work.RuntimeKubernetes && failed == Verify:
		return Retire, 4
	}
	return 0, 0
}

func (r *Run) setRetiring(command *Command, previous Revision) {
	if command.Token.Phase != Drain && command.Token.Phase != Retire {
		return
	}
	if command.Remove {
		command.Retiring = previous
		return
	}
	if r.Discarding {
		command.Retiring, command.Discard = command.Desired, true
		return
	}
	if r.Restoring {
		command.Retiring = command.Desired
		return
	}
	if previous != command.Desired || command.Ordinal != command.PreviousOrdinal {
		command.Retiring = previous
	}
}

func (r *Run) nextPhase(last Token, kind work.RuntimeKind) Phase {
	if last.Phase == Retire || (last.Phase == Drain && last.Target.Kind != work.RuntimeKubernetes) {
		return Prepare
	}
	if kind != work.RuntimeKubernetes {
		return last.Phase + 1
	}
	switch last.Phase {
	case Shift:
		return VerifyServing
	case VerifyServing:
		if r.Restoring {
			return RestoreSelector
		}
		return Drain
	case RestoreSelector:
		return Drain
	case Drain:
		return Retire
	case Prepare, Verify, Retire, Restore:
	}
	return last.Phase + 1
}

func (s *State) Record(result Result) error {
	r := s.Run
	if r == nil || result.Token.OperationID != r.Plan.OperationID {
		return errcode.AGENT003
	}
	if result.Effect < Succeeded || result.Effect > Unknown || result.ObservedAt.IsZero() {
		return errcode.RUN002
	}
	if r.Current == nil || result.Token != r.Current.Token {
		if slices.ContainsFunc(r.Results, func(prior Result) bool {
			return prior.Token == result.Token && prior.Effect == result.Effect && prior.PreviousStopped == result.PreviousStopped &&
				prior.Completed == result.Completed
		}) {
			return nil
		}
		return errcode.WORK001
	}
	if result.PreviousStopped && (!r.Current.Exclusive || result.Token.Phase != Prepare || result.Effect != Failed) {
		return errcode.WORK001
	}
	if r.UncertainAt.After(result.ObservedAt) ||
		(!r.UncertainAt.IsZero() && r.UncertainAt.Equal(result.ObservedAt) && result.Effect != Unknown) {
		return errcode.WORK001
	}
	s.recordCurrent(result)
	return nil
}

func (s *State) recordCurrent(result Result) {
	r := s.Run
	command := *r.Current
	if reissuable(command, result) {
		// The node refused the envelope without running it, such as for a
		// policy generation that moved on. Nothing is settled: the same step
		// is issued once more, bound to a new receipt. A fresh rejection
		// can also resolve an earlier unknown result for this attempt.
		r.Status, r.UncertainAt = Pending, time.Time{}
		r.Current.Reissued, r.Current.Receipt = true, nil
		return
	}
	if command.Reclaim {
		s.recordReclaim(command, result)
		return
	}
	index := r.progressIndex()
	if !command.Discard {
		// A discard keeps the failed stage as the target's progress.
		r.Progress[index].Phase = result.Token.Phase
		r.Progress[index].Effect = result.Effect
	}
	r.Progress[index].ObservedAt = result.ObservedAt
	if result.Effect == Unknown || (result.Token.Phase == RestoreSelector && result.Effect == Failed) {
		r.Status, r.UncertainAt = EffectUnknown, result.ObservedAt
		return
	}

	r.Results = append(r.Results, result)
	r.Current, r.UncertainAt = nil, time.Time{}
	if command.Restart && command.Token.Target.Kind == work.RuntimeKubernetes &&
		command.Token.Phase == Prepare && result.Effect == Failed {
		r.Status = Pending
		return
	}
	if command.Token.Phase == Restore {
		r.Status = Unsuccessful
		if r.Shifted > 0 {
			r.Status = PartiallyApplied
		}
		if result.Effect == Failed {
			r.Status, r.UncertainAt, r.Current = EffectUnknown, result.ObservedAt, &command
			r.Results = r.Results[:len(r.Results)-1]
		}
		return
	}
	if command.Discard {
		s.settleDiscard(command, result.Effect)
		return
	}
	if result.Effect == Failed {
		switch {
		case command.Remove:
			// The removed slot kept serving its revision, so nothing is retained.
			r.fail()
		case r.Plan.Resume && result.Token.Phase == Prepare && !result.Completed && !result.PreviousStopped:
			// A rejected resume never created its new instance. Keeping that
			// unused ordinal would prevent a later stop after a successful retry.
			r.fail()
		case discardable(command, result):
			s.retainFailedCandidate(command, false, true)
			r.Discarding, r.Status = true, Pending
		case result.Token.Phase != VerifyServing:
			// A Prepare the node only rejected had no effect, unless it stopped
			// the serving instance first, so it left no candidate to reclaim.
			s.retainFailedCandidate(command, result.PreviousStopped,
				result.Token.Phase != Prepare || result.Completed || result.PreviousStopped)
			r.fail()
		case command.Previous.valid() && command.Previous != command.Desired:
			r.Restoring, r.Status = true, Pending
		default:
			// No other revision served before the shift, so the selector stays.
			r.fail()
		}
		return
	}
	r.Status = Pending
	s.advance(command)
}

// reissuable reports a first rejection of a discard or reclaim, on Docker or
// Kubernetes. A rejected command had no effect, unlike one the node completed
// with a failure code, and it is reissued only once.
func reissuable(command Command, result Result) bool {
	return command.Discard && !command.Reissued && result.Effect == Failed && !result.Completed && !result.PreviousStopped
}

// Reissuing reports that the command last recorded is open again for its single
// reissue: a rejected discard or reclaim that no result settled.
func (s *State) Reissuing(token Token) bool {
	r := s.Run
	return r != nil && r.Status == Pending && r.Current != nil && r.Current.Token == token && r.Current.Reissued
}

// recordReclaim settles the retirement of a retained instance of an earlier
// run. Only a retired instance leaves Retained. A failed one stays for the next
// rollout, and either way this rollout goes on to the target's Prepare. An
// unknown result holds the rollout like any other.
func (s *State) recordReclaim(command Command, result Result) {
	r := s.Run
	if result.Effect == Unknown {
		r.Status, r.UncertainAt = EffectUnknown, result.ObservedAt
		return
	}
	r.Results = append(r.Results, result)
	r.Current, r.UncertainAt, r.Status = nil, time.Time{}, Pending
	if result.Effect == Succeeded {
		s.updateTarget(command, func(target *TargetState) {
			kind := command.Token.Target.Kind
			target.Retained = slices.DeleteFunc(target.Retained, func(kept RetainedInstance) bool {
				return kept.Is(kind, command.Retiring, command.ReclaimOrdinal)
			})
			if len(target.Retained) == 0 {
				target.Retained = nil
			}
		})
	}
	r.markReclaimed(command)
}

// SkipReclaim records that the signer found no ground to sign the reclaim, so
// this rollout leaves the instance retained and goes on.
func (s *State) SkipReclaim(token Token) error {
	r := s.Run
	if r == nil || r.Current == nil || !r.Current.Reclaim || r.Current.Token != token || r.Status != Pending {
		return errcode.WORK001
	}
	r.markReclaimed(*r.Current)
	r.Current = nil
	return nil
}

func (r *Run) markReclaimed(command Command) {
	r.Reclaimed = append(r.Reclaimed, ReclaimedInstance{Placement: command.PlacementID, Target: command.Token.Target.TargetID,
		Revision: command.Retiring.ID, Ordinal: command.ReclaimOrdinal})
}

func (r *Run) progressIndex() int {
	index := r.TargetIndex
	for _, deployment := range r.Plan.Deployments[:r.PlacementIndex] {
		index += len(deployment.Targets)
	}
	return index
}

func (s *State) advance(command Command) {
	switch command.Token.Phase {
	case Prepare:
		if command.Restart && command.Token.Target.Kind == work.RuntimeKubernetes {
			s.updateTarget(command, func(target *TargetState) { target.AppliedOrdinal = command.Ordinal })
			s.Run.Shifted++
			s.completeTarget(command)
			return
		}
		s.updateTarget(command, func(target *TargetState) {
			retain(target, RetainedInstance{Revision: command.Desired, Operation: s.Run.Plan.OperationID}, command.Ordinal)
			if command.Exclusive && (command.Previous != command.Desired || command.PreviousOrdinal != command.Ordinal) {
				retain(target, RetainedInstance{Revision: command.Previous}, command.PreviousOrdinal)
				target.Serving = Revision{}
			}
		})
	case Verify, VerifyServing, Restore:
	case Shift:
		s.updateTarget(command, func(target *TargetState) {
			retain(target, RetainedInstance{Revision: target.Serving}, target.AppliedOrdinal)
			target.Serving, target.AppliedOrdinal = command.Desired, command.Ordinal
		})
		s.Run.Shifted++
	case RestoreSelector:
		s.updateTarget(command, func(target *TargetState) {
			retain(target, RetainedInstance{Revision: target.Serving}, target.AppliedOrdinal)
			// Restoring the selector brings back the same Deployment, including
			// the last restart it completed before the failed replacement.
			target.Serving, target.AppliedOrdinal = command.Previous, command.PreviousOrdinal
		})
		s.Run.Shifted--
	case Drain:
		if command.Remove {
			s.removeTarget(command)
			s.completeTarget(command)
		} else if command.Token.Target.Kind != work.RuntimeKubernetes {
			s.finishTarget(command)
		}
	case Retire:
		s.finishTarget(command)
	}
}

func (r *Run) fail() {
	r.Status = Unsuccessful
	if r.Applied() {
		r.Status = PartiallyApplied
	}
}

// Applied includes the confirmed removals of a stop, which has no Shift.
func (r *Run) Applied() bool {
	return r.Shifted > 0 || r.Plan.Stop && (r.TargetIndex > 0 || r.PlacementIndex > 0)
}

// discardable reports whether a failed stage left a separate candidate
// instance behind: a Verify that ran out of time, or a Prepare the node
// completed with a failure code. A rejected Prepare had no effect. A candidate
// equal to the instance that served before this run only converged that
// instance, so it is never discarded. A restart keeps its own failure handling.
// A Kubernetes candidate keeps one Deployment per revision, so only a revision
// other than the selected one is discarded.
func discardable(command Command, result Result) bool {
	failedStage := result.Token.Phase == Verify ||
		(result.Token.Phase == Prepare && result.Completed && !result.PreviousStopped)
	return failedStage && !command.Restart && command.Desired.valid() &&
		(command.Previous != command.Desired || command.PreviousOrdinal != command.Ordinal)
}

// settleDiscard ends the run after the failed candidate's retirement settles.
// Only a retired candidate leaves Retained. The last healthy revision and the
// serving instance stay as they were.
func (s *State) settleDiscard(command Command, effect Effect) {
	if effect == Succeeded {
		s.updateTarget(command, func(target *TargetState) {
			kind := command.Token.Target.Kind
			if target.Serving != command.Retiring || (kind != work.RuntimeKubernetes && target.AppliedOrdinal != command.retiredOrdinal()) {
				target.Retained = slices.DeleteFunc(target.Retained, func(r RetainedInstance) bool {
					return r.Is(kind, command.Retiring, command.retiredOrdinal())
				})
			}
		})
	}
	s.Run.fail()
}

// removeTarget forgets a slot whose instance a scale-down retired.
func (s *State) removeTarget(command Command) {
	placement := s.Placements[command.PlacementID]
	delete(placement.Targets, command.Token.Target.TargetID)
	s.Placements[command.PlacementID] = placement
}

func (s *State) finishTarget(command Command) {
	// Only instances this drain retired or that now serve leave Retained.
	// Another retained instance keeps its protection until it is retired.
	s.updateTarget(command, func(target *TargetState) {
		kind := command.Token.Target.Kind
		target.Retained = slices.DeleteFunc(target.Retained, func(r RetainedInstance) bool {
			return r.Is(kind, command.Retiring, command.retiredOrdinal()) || r.Is(kind, command.Desired, command.Ordinal) ||
				r.Is(kind, target.Serving, target.AppliedOrdinal)
		})
		if len(target.Retained) == 0 {
			target.Retained = nil
		}
	})
	if s.Run.Restoring {
		s.Run.Progress[s.Run.progressIndex()].Effect = Failed
		s.Run.fail()
		return
	}
	s.completeTarget(command)
}

// retainFailedCandidate keeps a failed candidate protected until it is
// retired, marked as this run's candidate. The serving instance an exclusive
// Prepare stopped is kept too, but it was routed before, so it is never
// recovered as a candidate.
func (s *State) retainFailedCandidate(command Command, previousStopped, candidate bool) {
	s.updateTarget(command, func(target *TargetState) {
		retain(target, RetainedInstance{Revision: command.Desired, Operation: s.Run.Plan.OperationID, Candidate: candidate}, command.Ordinal)
		if previousStopped {
			retain(target, RetainedInstance{Revision: target.Serving}, target.AppliedOrdinal)
			target.Serving = Revision{}
		}
	})
}

func (s *State) updateTarget(command Command, update func(*TargetState)) {
	if s.Placements == nil {
		s.Placements = make(map[work.ID]PlacementState)
	}
	placement := s.Placements[command.PlacementID]
	if placement.Targets == nil {
		placement.Targets = make(map[work.ID]TargetState)
	}
	// Keep the approved topology even if the first candidate fails.
	for _, target := range s.Run.Plan.Deployments[s.Run.PlacementIndex].Targets {
		if _, exists := placement.Targets[target.Ref.TargetID]; !exists {
			target.Removed, target.RemovalGap = false, 0
			placement.Targets[target.Ref.TargetID] = TargetState{Target: target}
		}
	}
	id := command.Token.Target.TargetID
	state := placement.Targets[id]
	update(&state)
	placement.Targets[id] = state
	s.Placements[command.PlacementID] = placement
}

// retain keeps an instance at its ordinal. An element already kept for the
// same instance takes the newer facts: a failed candidate stays one.
func retain(target *TargetState, instance RetainedInstance, ordinal uint64) {
	if !instance.valid() {
		return
	}
	instance.RestartOrdinal = &ordinal
	kind := target.Target.Ref.Kind
	if i := slices.IndexFunc(target.Retained, func(r RetainedInstance) bool { return r.Is(kind, instance.Revision, ordinal) }); i >= 0 {
		kept := &target.Retained[i]
		if kept.RestartOrdinal == nil {
			kept.RestartOrdinal = instance.RestartOrdinal
		}
		if kept.Operation == (work.ID{}) {
			kept.Operation = instance.Operation
		}
		kept.Candidate = kept.Candidate || instance.Candidate
		return
	}
	target.Retained = append(target.Retained, instance)
}

// retiredOrdinal is the restart ordinal of the instance a Drain or Retire
// retires: the failed candidate for a discard, the previous instance otherwise.
func (c Command) retiredOrdinal() uint64 {
	if c.Reclaim {
		return c.ReclaimOrdinal
	}
	if c.Discard {
		return c.Ordinal
	}
	return c.PreviousOrdinal
}

func (s *State) completeTarget(command Command) {
	r := s.Run
	deployment := r.Plan.Deployments[r.PlacementIndex]
	r.TargetIndex++
	if r.TargetIndex < len(deployment.Targets) {
		return
	}
	placement := s.Placements[command.PlacementID]
	if placement.LastHealthy != command.Desired {
		placement.LastHealthy, placement.PreviousHealthy = command.Desired, placement.LastHealthy
		s.Placements[command.PlacementID] = placement
	}
	r.TargetIndex = 0
	r.PlacementIndex++
	if r.PlacementIndex == len(r.Plan.Deployments) {
		r.Status = Successful
	}
}

// StopSettled ends a rollout once its caller has established that no effect can arrive.
func (s *State) StopSettled(operation work.ID, applied bool) error {
	r := s.Run
	if r == nil || r.Plan.OperationID != operation || (r.Status != Pending && r.Status != EffectUnknown) {
		return errcode.WORK002
	}
	r.Current, r.UncertainAt = nil, time.Time{}
	r.fail()
	if applied {
		r.Status = PartiallyApplied
	}
	return nil
}
