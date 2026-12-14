package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const RestartAction model.Action = "planAppRestart"

type RestartRequest struct {
	BaseGeneration work.Generation `json:"baseGeneration"`
	Service        string          `json:"service,omitempty"`
	PlacementRef   *work.ID        `json:"placementRef,omitempty"`
}

type RestartTarget struct {
	Placement, Target, Revision work.ID
	Service                     string
	Replicas                    uint32
	IssuedOrdinal               uint64
	AppliedOrdinal              uint64
	Runtime                     work.RuntimeKind
	Availability                string
	FixedPort, SingleWriter     bool
	SupportsRestart             bool
}

type RestartChange struct {
	Placement, Target, Revision work.ID
	Service                     string
	Before, After               uint64
	Interruption                string
	AdditionalReplicas          uint32
	Replicas                    uint32 `json:",omitempty"`
}

type RestartReview struct {
	Changes []RestartChange
	Risk    model.Risk
}

func (review RestartReview) Step(number work.StepNumber) (RatedStep, error) {
	if number == 0 || uint64(number) > uint64(len(review.Changes)) {
		return RatedStep{}, errcode.PLAN003
	}
	change := review.Changes[number-1]
	if change.After == 0 || change.After <= change.Before {
		return RatedStep{}, errcode.PLAN003
	}
	encoded, err := json.Marshal(change)
	if err != nil {
		return RatedStep{}, err
	}
	return rate(Step{Stage: Restart, EffectDigest: sha256.Sum256(append([]byte("codename/restart/v1\x00"), encoded...)),
		Interrupts: change.Interruption != ""}, false), nil
}

type RestartRows interface {
	// ResolveRestart reads the active target instances and live capabilities in the plan transaction.
	ResolveRestart(context.Context, ports.TenantTx, ports.ScopedResource, RestartRequest) ([]RestartTarget, error)
	// AcceptRestart locks the placements, reserves the reviewed ordinals and binds them to the accepted Operation.
	AcceptRestart(context.Context, ports.TenantTx, model.ChangePlan, ports.ScopedResource, RestartReview) error
}

func AnalyzeRestart(request RestartRequest, targets []RestartTarget) (RestartReview, error) {
	if request.BaseGeneration == 0 || (request.Service != "" && !validRestartService(request.Service)) || !validOptionalID(request.PlacementRef) {
		return RestartReview{}, errcode.REQ006
	}
	review := RestartReview{Risk: model.RiskSafe}
	seen := make(map[[2]work.ID]bool)
	placements := make(map[work.ID]RestartTarget)
	counts := make(map[work.ID]uint32)
	for _, target := range targets {
		if !request.selects(target) {
			continue
		}
		key := [2]work.ID{target.Placement, target.Target}
		if err := target.validate(seen[key]); err != nil {
			return RestartReview{}, err
		}
		seen[key] = true
		if first, ok := placements[target.Placement]; ok && !first.samePlacement(target) {
			return RestartReview{}, errcode.RES002
		}
		placements[target.Placement] = target
		counts[target.Placement]++
		change := describeRestart(target)
		if change.Interruption != "" && (target.Runtime != work.RuntimeDocker || target.Replicas > 1) {
			return RestartReview{}, errcode.RUN001
		}
		if change.Interruption != "" {
			review.Risk = model.RiskChange
		}
		review.Changes = append(review.Changes, change)
	}
	switch {
	case len(review.Changes) == 0:
		return RestartReview{}, errcode.RES001
	case len(review.Changes) > 500:
		return RestartReview{}, errcode.REQ006
	}
	if err := checkRestartCoverage(placements, counts); err != nil {
		return RestartReview{}, err
	}
	sortRestartChanges(review.Changes, placements)
	return review, nil
}

func sortRestartChanges(changes []RestartChange, placements map[work.ID]RestartTarget) {
	slices.SortFunc(changes, func(a, b RestartChange) int {
		// A Docker Shift must be step 4n+2. Connector restarts take one
		// command each, so put them after the four-command Docker groups.
		if placements[a.Placement].Runtime != placements[b.Placement].Runtime {
			if placements[a.Placement].Runtime == work.RuntimeDocker {
				return -1
			}
			return 1
		}
		if a.Placement != b.Placement {
			return slices.Compare(a.Placement[:], b.Placement[:])
		}
		return slices.Compare(a.Target[:], b.Target[:])
	})
}

func checkRestartCoverage(placements map[work.ID]RestartTarget, counts map[work.ID]uint32) error {
	for id, target := range placements {
		// Docker restarts every occupied slot. A single connector rolls all Pods.
		want := target.Replicas
		if target.Runtime == work.RuntimeKubernetes {
			if want > work.MaxKubernetesReplicas {
				return errcode.REQ006
			}
			want = 1
		}
		if counts[id] != want {
			return errcode.WithDetail(errcode.RES002, "재시작할 배치의 전체 대상이 준비되어야 합니다.")
		}
	}
	return nil
}

func (first RestartTarget) samePlacement(target RestartTarget) bool {
	return first.Runtime == target.Runtime && first.Replicas == target.Replicas && first.Revision == target.Revision &&
		first.IssuedOrdinal == target.IssuedOrdinal && first.Service == target.Service
}

func (r RestartRequest) selects(target RestartTarget) bool {
	return target.Replicas != 0 && (r.Service == "" || target.Service == r.Service) &&
		(r.PlacementRef == nil || target.Placement == *r.PlacementRef)
}

func (t RestartTarget) validate(duplicate bool) error {
	if !t.SupportsRestart || (t.Runtime != work.RuntimeDocker && t.Runtime != work.RuntimeKubernetes) {
		return errcode.RUN001
	}
	if t.Placement == (work.ID{}) || t.Target == (work.ID{}) || t.Revision == (work.ID{}) ||
		duplicate || t.IssuedOrdinal >= math.MaxInt64 || t.AppliedOrdinal > t.IssuedOrdinal {
		return errcode.RES002
	}
	return nil
}

func describeRestart(target RestartTarget) RestartChange {
	change := RestartChange{Placement: target.Placement, Target: target.Target, Revision: target.Revision,
		Service: target.Service, Before: target.AppliedOrdinal, After: target.IssuedOrdinal + 1}
	if target.Replicas > 1 {
		change.Replicas = target.Replicas
	}
	change.Interruption = runtime.RestartInterruption(target.Availability, target.FixedPort, target.SingleWriter)
	if change.Interruption == "" {
		change.AdditionalReplicas = 1
	}
	return change
}

func validRestartService(name string) bool {
	canonical, err := validate.DNSName(name)
	return err == nil && canonical == name && !strings.Contains(name, ".")
}

func (s Store) resolveRestart(ctx context.Context, tx ports.TenantTx, resource ports.ScopedResource, input json.RawMessage) (RestartReview, error) {
	var request RestartRequest
	if err := decode(input, &request); err != nil {
		return RestartReview{}, err
	}
	if request.BaseGeneration != resource.Resource.Generation {
		return RestartReview{}, errcode.PLAN003
	}
	targets, err := s.Restarts.ResolveRestart(ctx, tx, resource, request)
	if err != nil {
		return RestartReview{}, err
	}
	return AnalyzeRestart(request, targets)
}

func (r *rows) restartBoundary(ctx context.Context, base plans.Boundary, input json.RawMessage) (plans.Boundary, error) {
	if r.store.Restarts == nil {
		return plans.Boundary{}, errcode.PLATFORM001
	}
	review, err := r.store.resolveRestart(ctx, r.tx, base.Resource, input)
	if err != nil {
		return plans.Boundary{}, err
	}
	base.DiffDigest, err = digest("app-restart-review", review)
	base.Policy.Risk = review.Risk
	for _, change := range review.Changes {
		base.Changes = append(base.Changes, plans.ChangeUnit{Target: change.Placement, Transition: RestartAction})
	}
	return base, err
}

func (s Store) applyRestart(ctx context.Context, tx ports.TenantTx, plan model.ChangePlan) error {
	rows, err := s.Plans.InTenant(tx)
	if err != nil {
		return err
	}
	metadata, err := rows.Metadata(ctx, plan.ID)
	if err != nil {
		return err
	}
	review, err := s.resolveRestart(ctx, tx, metadata.Resource, metadata.Input)
	if err != nil {
		return err
	}
	fingerprint, err := digest("app-restart-review", review)
	if err != nil {
		return err
	}
	if fingerprint != metadata.DiffDigest || review.Risk != plan.Risk {
		return errcode.PLAN003
	}
	return s.Restarts.AcceptRestart(ctx, tx, plan, metadata.Resource, review)
}
