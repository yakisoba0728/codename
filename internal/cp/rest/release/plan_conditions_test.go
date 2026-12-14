package release

import (
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/ports"
)

// TestPlanConditionsShowFreshMFA marks a plan that a person must prove fresh MFA to apply while it can still be applied.
func TestPlanConditionsShowFreshMFA(t *testing.T) {
	for _, tc := range []struct {
		human, fresh bool
		phase        model.PlanPhase
		want         bool
	}{
		{true, true, model.PlanReady, true}, {true, true, model.PlanAwaitingApproval, true},
		{true, false, model.PlanReady, false}, {false, true, model.PlanReady, false}, {true, true, model.PlanApplied, false},
	} {
		conditions := planConditions(model.ChangePlan{Action: "planEnvironmentCreate", Phase: tc.phase},
			ports.PlanPresentation{FreshMFA: tc.fresh, CreatedAt: time.Now()}, tc.human)
		got := slices.ContainsFunc(conditions, func(condition server.Condition) bool {
			return condition.Type == "ApplyStepUpRequired" && condition.Status == "True"
		})
		if got != tc.want {
			t.Errorf("human=%t fresh=%t phase=%s: conditions %+v", tc.human, tc.fresh, tc.phase, conditions)
		}
	}
}

// TestPlanApprovalRequirementsNameThePendingPerson lists another person's approval for every plan awaiting it,
// including a person's own held skip or rollback, and drops it once the plan is approved and Ready.
func TestPlanApprovalRequirementsNameThePendingPerson(t *testing.T) {
	person := []server.ApprovalRequirement{{Count: 1, Kind: "person"}}
	for _, tc := range []struct {
		action model.Action
		phase  model.PlanPhase
		human  bool
		want   []server.ApprovalRequirement
	}{
		{"planResolveHeldOperation", model.PlanAwaitingApproval, true, person},
		{"planAppDeploy", model.PlanAwaitingApproval, false, person},
		{"planResolveHeldOperation", model.PlanReady, true, []server.ApprovalRequirement{}},
		{"planResolveHeldOperation", model.PlanStale, true, []server.ApprovalRequirement{}},
		{model.PlanTransitionAdoption, model.PlanReady, true, []server.ApprovalRequirement{{Count: 1, Kind: "mfa"}}},
	} {
		got := planApprovalRequirements(model.ChangePlan{Action: tc.action, Phase: tc.phase}, tc.human)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s %s human=%t: required approvals %+v, want %+v", tc.action, tc.phase, tc.human, got, tc.want)
		}
	}
}
