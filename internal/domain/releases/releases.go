// Package releases tracks desired revisions separately from observed rollout progress.
package releases

import (
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

type Revision struct {
	ID     work.ID
	Digest work.Digest
}

func (r Revision) valid() bool {
	return r.ID != (work.ID{}) && r.Digest != (work.Digest{})
}

type Target struct {
	Ref        work.TargetRef
	ResourceID work.ID
	HostID     work.ID
	Exclusive  bool
	// Removed marks a Docker slot a live scale-down takes out of service. Its
	// instance is retired after every kept slot has shifted, so the route no
	// longer names it when it stops (docker-scale-down ruling).
	Removed bool `json:",omitzero"`
	// RemovalGap counts already retired slots immediately before this Drain.
	RemovalGap work.StepNumber `json:",omitzero"`
}

type Deployment struct {
	PlacementID    work.ID
	Revision       Revision
	Targets        []Target
	RestartOrdinal uint64
}

type Plan struct {
	OperationID work.ID
	Generation  work.Generation
	Fence       work.ResourceFence
	Rollback    bool
	Restart     bool
	// Stop is a reviewed, single-placement retirement with no kept slot.
	Stop        bool `json:",omitzero"`
	Resume      bool `json:",omitzero"`
	Deployments []Deployment
}

type TargetState struct {
	Target         Target
	Serving        Revision
	AppliedOrdinal uint64
	Retained       []RetainedInstance
}

// RetainedInstance is an instance a target keeps protected until it is
// retired: its revision, its restart ordinal, the operation that started it and
// whether it is a failed candidate. It embeds the revision, so an element
// written before the other fields read as before. Such an element has no
// ordinal and only protects its revision (failed-candidate follow-up ruling
// R-3).
type RetainedInstance struct {
	Revision
	RestartOrdinal *uint64 `json:",omitempty"`
	Operation      work.ID `json:",omitzero"`
	Candidate      bool    `json:",omitzero"`
}

// Instance returns the retained instance of a revision at a restart ordinal.
func Instance(revision Revision, ordinal uint64) RetainedInstance {
	return RetainedInstance{Revision: revision, RestartOrdinal: &ordinal}
}

// Is reports whether the element is the instance of the revision at the
// ordinal. A Kubernetes target keeps one instance per revision. A Docker
// element needs its ordinal, so one written without it never matches.
func (r RetainedInstance) Is(kind work.RuntimeKind, revision Revision, ordinal uint64) bool {
	if r.Revision != revision {
		return false
	}
	return kind == work.RuntimeKubernetes || (r.RestartOrdinal != nil && *r.RestartOrdinal == ordinal)
}

type PlacementState struct {
	LastHealthy     Revision
	PreviousHealthy Revision
	Targets         map[work.ID]TargetState
}

type State struct {
	Placements            map[work.ID]PlacementState
	Run                   *Run
	LastReleaseGeneration work.Generation
	LastReleaseFence      work.ResourceFence
}

type Phase uint8

const (
	Prepare Phase = iota + 1
	Verify
	Shift
	Drain
	VerifyServing
	RestoreSelector
	Retire
	Restore
)

type Effect uint8

const (
	Succeeded Effect = iota + 1
	Failed
	Unknown
)

type Status uint8

const (
	Pending Status = iota + 1
	Successful
	Unsuccessful
	PartiallyApplied
	EffectUnknown
)

type Token struct {
	OperationID work.ID
	Sequence    work.StepNumber
	Target      work.TargetRef
	Resource    work.ResourceRef
	Phase       Phase
}

type Command struct {
	Token       Token
	PlacementID work.ID
	Desired     Revision
	Retiring    Revision
	Previous    Revision
	Exclusive   bool
	Restart     bool
	// Remove retires the serving instance of a removed slot. It is the only
	// step the slot gets, and Retiring names the instance it stops.
	Remove bool `json:",omitzero"`
	// InitialDrain lets the apply notice open a stop even when an earlier
	// attempt retired the lowest slots and the first sequence is above one.
	InitialDrain    bool `json:",omitzero"`
	Ordinal         uint64
	PreviousOrdinal uint64
	RouteShiftIndex uint32
	Receipt         *ReceiptBinding
	// Discard marks the retirement of this run's own failed candidate. The
	// retired instance is Desired at Ordinal, not the previous instance.
	Discard bool `json:",omitzero"`
	// Reclaim marks the retirement of an instance an earlier failed run left
	// behind, issued before this target's Prepare in the reclaim step band. It
	// is also a Discard. The retired instance is Retiring at ReclaimOrdinal.
	Reclaim        bool   `json:",omitzero"`
	ReclaimOrdinal uint64 `json:",omitzero"`
	// Reissued marks a discard or reclaim, on Docker or Kubernetes, the node
	// rejected once. The rejection had no effect, so the same step is issued
	// once more with the current policy generation. A second rejection settles
	// it (failed-candidate follow-up ruling R-1).
	Reissued bool `json:",omitzero"`
}

// ReceiptBinding identifies the issued work that may settle this command.
type ReceiptBinding struct {
	Operation      work.ID `json:",omitzero"`
	Target, Agent  work.ID
	Step           work.StepNumber
	Digest         work.Digest
	ResourceID     work.ID
	Generation     work.Generation
	RestartOrdinal uint64
}

type Result struct {
	Token           Token
	Effect          Effect
	ObservedAt      time.Time
	PreviousStopped bool
	// Completed reports that the node ran the work to completion. A failed
	// effect that completed carries a failure code and can leave its instance
	// behind, unlike a rejection.
	Completed bool
}

type TargetProgress struct {
	PlacementID work.ID
	Target      work.TargetRef
	Phase       Phase
	Effect      Effect
	ObservedAt  time.Time
}

type Run struct {
	Plan            Plan
	Progress        []TargetProgress
	Results         []Result
	Current         *Command
	Status          Status
	PlacementIndex  int
	TargetIndex     int
	Shifted         int
	Previous        Revision
	PreviousOrdinal uint64
	RestartOrdinals map[work.ID]uint64
	UncertainAt     time.Time
	Restoring       bool
	// Discarding retires a Docker candidate that failed before its shift. The
	// run ends Unsuccessful once that retirement settles.
	Discarding bool `json:",omitzero"`
	// Reclaimed lists the retained instances this rollout already tried to
	// reclaim, whatever came of it. A failed or skipped one stays retained for
	// the next rollout, so it is not tried again here.
	Reclaimed []ReclaimedInstance `json:",omitempty"`
}

// ReclaimedInstance names a retained instance a rollout handled.
type ReclaimedInstance struct {
	Placement, Target work.ID
	Revision          work.ID
	Ordinal           uint64
}

func (s *State) Start(plan Plan) error {
	if replay, err := s.checkStart(plan); replay || err != nil {
		return err
	}
	if len(plan.Deployments) == 0 || plan.OperationID == (work.ID{}) || plan.Generation == 0 || plan.Fence == 0 || (plan.Restart && plan.Rollback) {
		return errcode.RUN002
	}
	progress, err := s.validateDeployments(plan)
	if err != nil {
		return err
	}
	run := &Run{Plan: clonePlan(plan), Progress: progress, Status: Pending}
	if plan.Restart {
		if s.Run != nil && !s.Run.Plan.Restart {
			s.LastReleaseGeneration, s.LastReleaseFence = s.Run.Plan.Generation, s.Run.Plan.Fence
		}
		run.RestartOrdinals = make(map[work.ID]uint64, len(plan.Deployments))
		for _, deployment := range plan.Deployments {
			run.RestartOrdinals[deployment.PlacementID] = deployment.RestartOrdinal
		}
	}
	s.Run = run
	return nil
}

func (s *State) checkStart(plan Plan) (bool, error) {
	if s.Run == nil {
		return false, nil
	}
	previous := s.Run.Plan
	if plan.OperationID == previous.OperationID {
		if samePlan(plan, previous) || samePlan(plan, s.Run.remainingPlan()) {
			return true, nil
		}
		return false, errcode.WORK001
	}
	generation, fence := previous.Generation, previous.Fence
	if previous.Restart && !plan.Restart {
		generation, fence = s.LastReleaseGeneration, s.LastReleaseFence
	}
	if plan.Generation <= generation || plan.Fence <= fence {
		return false, errcode.AGENT003
	}
	if s.Run.Status == Pending || s.Run.Status == EffectUnknown {
		return false, errcode.RES002
	}
	return false, nil
}

func (s *State) validateDeployments(plan Plan) ([]TargetProgress, error) {
	seen := make(map[work.ID]bool, len(plan.Deployments))
	resources := make(map[work.ID]bool)
	var progress []TargetProgress
	for _, deployment := range plan.Deployments {
		id := deployment.PlacementID
		if id == (work.ID{}) || seen[id] || !deployment.Revision.valid() || len(deployment.Targets) == 0 {
			return nil, errcode.RUN002
		}
		seen[id] = true
		state := s.Placements[id]
		if err := s.validateLifecycle(plan, deployment); err != nil {
			return nil, err
		}
		if err := state.validatePreviousDeployment(plan, deployment); err != nil {
			return nil, err
		}
		if err := validateRemoved(plan, deployment, state); err != nil {
			return nil, err
		}
		if err := validateTargets(deployment, state, resources); err != nil {
			return nil, err
		}
		for _, target := range deployment.Targets {
			progress = append(progress, TargetProgress{PlacementID: id, Target: target.Ref})
		}
	}
	return progress, nil
}

func (state PlacementState) validatePreviousDeployment(plan Plan, deployment Deployment) error {
	if plan.Restart && !state.canRestart(deployment) {
		return errcode.RES002
	}
	if plan.Rollback && !state.protects(deployment.Revision) {
		return errcode.RUN002
	}
	if len(state.Targets) > len(deployment.Targets) || (plan.Rollback && len(state.Targets) != len(deployment.Targets)) {
		return errcode.RES002
	}
	return nil
}

func (s *State) validateLifecycle(plan Plan, deployment Deployment) error {
	id := deployment.PlacementID
	if plan.Stop || plan.Resume {
		for other, p := range s.Placements {
			if other != id && len(p.Targets) != 0 {
				return errcode.RES002
			}
		}
	}
	if plan.Resume && (plan.Stop || plan.Restart || plan.Rollback || len(plan.Deployments) != 1 ||
		!s.CanResume(id, deployment.Revision, deployment.RestartOrdinal) ||
		slices.ContainsFunc(deployment.Targets, func(t Target) bool {
			return t.Removed || t.Ref.Kind != work.RuntimeDocker || t.Exclusive
		})) {
		return errcode.RES002
	}
	return nil
}

// CanResume permits a fresh instance only after the matching stop, or after
// an interrupted attempt to resume that same placement. A retry keeps the
// ordinals of serving slots and must advance the one for missing instances.
func (s State) CanResume(placement work.ID, revision Revision, ordinal uint64) bool {
	run := s.Run
	if run == nil || run.Current != nil || len(run.Plan.Deployments) != 1 || !revision.valid() ||
		ordinal == 0 || s.Placements[placement].LastHealthy != revision {
		return false
	}
	previous := run.Plan.Deployments[0]
	if previous.PlacementID != placement || previous.Revision != revision {
		return false
	}
	if run.Plan.Stop {
		return !run.Plan.Resume && run.Status == Successful && len(s.Placements[placement].Targets) == 0
	}
	return run.Plan.Resume && (run.Status == PartiallyApplied || run.Status == Unsuccessful) &&
		ordinal > previous.RestartOrdinal
}

// validateRemoved admits a scale-down: removed slots follow every kept slot,
// each serves the last healthy revision, and only an explicit stop removes
// every slot. A removed slot never belongs to a rollback or restart.
func validateRemoved(plan Plan, deployment Deployment, state PlacementState) error {
	kept, removed := 0, 0
	for _, target := range deployment.Targets {
		if !target.Removed {
			if removed > 0 || target.RemovalGap != 0 {
				return errcode.RUN002
			}
			kept++
			continue
		}
		removed++
		current := state.Targets[target.Ref.TargetID]
		serving := current.Serving
		if len(current.Retained) != 0 {
			return errcode.RES002
		}
		if plan.Rollback || plan.Restart || target.Ref.Kind != work.RuntimeDocker || target.Exclusive ||
			serving != deployment.Revision || state.LastHealthy != deployment.Revision {
			return errcode.RES002
		}
	}
	if plan.Stop {
		if len(plan.Deployments) != 1 || kept != 0 || removed == 0 || removed != len(state.Targets) {
			return errcode.RUN002
		}
	} else if removed > 0 && kept == 0 {
		return errcode.RUN002
	}
	return nil
}

func (s PlacementState) canRestart(deployment Deployment) bool {
	return deployment.RestartOrdinal > 0 && deployment.Revision == s.LastHealthy &&
		len(s.Targets) == len(deployment.Targets) && !slices.ContainsFunc(deployment.Targets, func(target Target) bool {
		current := s.Targets[target.Ref.TargetID]
		return current.Serving != deployment.Revision || deployment.RestartOrdinal <= current.AppliedOrdinal
	})
}

func validateTargets(deployment Deployment, state PlacementState, resources map[work.ID]bool) error {
	targets := make(map[work.ID]bool, len(deployment.Targets))
	hosts := make(map[work.ID]bool, len(deployment.Targets))
	kind := deployment.Targets[0].Ref.Kind
	for _, target := range deployment.Targets {
		if err := validateTarget(target, kind, len(deployment.Targets)); err != nil {
			return err
		}
		id := target.Ref.TargetID
		if targets[id] || resources[target.ResourceID] || (target.HostID != (work.ID{}) && hosts[target.HostID]) {
			return errcode.RES002
		}
		if existing, ok := state.Targets[id]; ok && !existing.Target.sameSlot(target) {
			return errcode.RES002
		}
		targets[id], resources[target.ResourceID], hosts[target.HostID] = true, true, true
	}
	for id := range state.Targets {
		if !targets[id] {
			return errcode.RES002
		}
	}
	return nil
}

// sameSlot compares the slot a target names, ignoring a scale-down's mark.
func (t Target) sameSlot(other Target) bool {
	t.Removed, other.Removed = false, false
	t.RemovalGap, other.RemovalGap = 0, 0
	return t == other
}

func validateTarget(target Target, kind work.RuntimeKind, count int) error {
	if target.Ref.Kind != kind || target.Ref.AgentID == (work.ID{}) ||
		target.Ref.TargetID == (work.ID{}) || target.ResourceID == (work.ID{}) {
		return errcode.RUN002
	}
	switch kind {
	case work.RuntimeDocker:
		if target.HostID == (work.ID{}) || (target.Exclusive && count != 1) {
			return errcode.RUN002
		}
	case work.RuntimeKubernetes:
		if target.Exclusive || target.HostID != (work.ID{}) || count != 1 {
			return errcode.RUN001
		}
	case work.RuntimeSwarm:
		return errcode.RUN001
	default:
		return errcode.RUN002
	}
	return nil
}

func clonePlan(plan Plan) Plan {
	plan.Deployments = slices.Clone(plan.Deployments)
	for i := range plan.Deployments {
		plan.Deployments[i].Targets = slices.Clone(plan.Deployments[i].Targets)
	}
	return plan
}

// remainingPlan mirrors the worker's active assignments when it reloads a
// running operation. Only a successful removal can disappear. Keep the
// original plan and progress intact so an outstanding Drain never moves.
func (r *Run) remainingPlan() Plan {
	plan := clonePlan(r.Plan)
	index := 0
	for i, deployment := range plan.Deployments {
		active := deployment.Targets[:0]
		var gap work.StepNumber
		for _, target := range deployment.Targets {
			if index >= len(r.Progress) {
				return Plan{}
			}
			progress := r.Progress[index]
			index++
			if target.Removed && progress.Phase == Drain && progress.Effect == Succeeded {
				gap += target.RemovalGap + 1
				continue
			}
			target.RemovalGap += gap
			gap = 0
			active = append(active, target)
		}
		plan.Deployments[i].Targets = active
	}
	return plan
}

func samePlan(a, b Plan) bool {
	return a.OperationID == b.OperationID && a.Generation == b.Generation && a.Fence == b.Fence &&
		a.Rollback == b.Rollback && a.Restart == b.Restart && a.Stop == b.Stop && a.Resume == b.Resume &&
		slices.EqualFunc(a.Deployments, b.Deployments, func(a, b Deployment) bool {
			return a.PlacementID == b.PlacementID && a.Revision == b.Revision && a.RestartOrdinal == b.RestartOrdinal && slices.Equal(a.Targets, b.Targets)
		})
}
