package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func (s *session) reviewTime() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Keep machine output unchanged. Only a matching, unexpired plan may offer
// a command to apply. The normal apply path still rereads it and checks the
// digest, the actor's approvals, fresh MFA and destructive confirmation.
func (s *session) showPlan(data []byte, guard protector, link Connection, expected *client.UID) error {
	if err := s.show(data, guard); err != nil || s.output != "table" || aiCredential(guard) {
		return err
	}
	plan, err := reviewedPlan(data, link.Organization)
	if err != nil || plan.Kind != "ChangePlan" || expected != nil && plan.Metadata.Uid != *expected {
		return nil
	}
	status := plan.Status
	if !status.ExpiresAt.After(s.reviewTime()) || !status.Phase.Valid() {
		return nil
	}
	var out strings.Builder
	fmt.Fprintf(&out, "\n%s  %s  ·  %s  ·  %s %s\n", s.message("Plan", "계획"), plan.Metadata.Uid, status.Phase, s.message("risk", "위험"), status.Risk)
	fmt.Fprintf(&out, "%s  %s\n", s.message("Expires", "만료"), status.ExpiresAt.UTC().Format(time.RFC3339))
	for _, diff := range status.Diff {
		fmt.Fprintf(&out, "  %s  %s\n", cell(string(diff.Change)), cell(diff.Path))
	}
	if dns := status.OwnershipChallenge; dns != nil {
		fmt.Fprintf(&out, "%s\nTXT  %s  %s\n", s.message("Before applying, publish this DNS record.", "적용하기 전에 DNS에 다음 레코드를 추가하세요."), cell(dns.TxtName), cell(dns.TxtValue))
	}
	switch {
	case awaitingApproval(plan):
		s.approvalReview(&out, plan)
	case status.Phase == client.ChangePlanStatusPhaseReady:
		if status.Irreversible || status.Risk == client.RiskDestructive {
			fmt.Fprintln(&out, s.message("Review the irreversible effects and confirm the target name in the terminal.", "되돌릴 수 없는 영향을 확인하고 터미널에서 대상 이름을 입력하세요."))
		}
		fmt.Fprintf(&out, "%s\ncodename plan apply %s --plan-digest %s\n", s.message("After review, apply this exact plan.", "검토한 계획을 적용하려면 다음 명령을 실행하세요."), plan.Metadata.Uid, status.Digest)
	case status.OperationRef != nil && nonzeroID(*status.OperationRef):
		fmt.Fprintf(&out, "codename operation wait %s\n", *status.OperationRef)
	}
	_, err = fmt.Fprint(s.Stdout, out.String())
	return err
}

func (s *session) approvalReview(w io.Writer, plan client.ChangePlan) {
	_, _ = fmt.Fprintf(w, "%s\ncodename plan show %s -o json\n",
		s.message("Share the review with another person. Match the plan ID and digest in the approval inbox.",
			"다른 사람에게 검토 자료를 전달하고 승인 목록에서 계획 ID와 다이제스트를 대조하세요."), plan.Metadata.Uid)
	if org := plan.Metadata.Org; org != nil && nonzeroID(*org) {
		_, _ = fmt.Fprintf(w, "codename approval list --org-id %s\n", *org)
	}
	_, _ = fmt.Fprintln(w, s.message("Use approval show for the matching request. Once approved, it shows the requester how to apply with --approval-ref.",
		"일치하는 요청을 approval show로 확인하세요. 승인되면 요청자가 --approval-ref로 적용할 명령이 표시됩니다."))
}

// The approval name repeats its UID. Show the plan it belongs to instead.
func (s *session) approvalRows(w io.Writer, items []any) error {
	if _, err := fmt.Fprintln(w, s.message("APPROVAL ID\tPLAN ID\tSTATUS\tEXPIRES\tPLAN DIGEST",
		"승인 요청 ID\t계획 ID\t상태\t만료\t계획 다이제스트")); err != nil {
		return err
	}
	for _, item := range items {
		a, _ := item.(map[string]any)
		meta, _ := a["metadata"].(map[string]any)
		spec, _ := a["spec"].(map[string]any)
		status, _ := a["status"].(map[string]any)
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", cell(meta["uid"]), cell(spec["planRef"]),
			cell(status["phase"]), cell(status["expiresAt"]), cell(spec["planDigest"])); err != nil {
			return err
		}
	}
	return nil
}

// The requester owns the plan. A reviewer may only be able to read the
// approval, so keep review and application separate from the decision.
func (s *session) showApproval(data []byte, guard protector, input request) error {
	if err := s.show(data, guard); err != nil || aiCredential(guard) {
		return err
	}
	var a client.Approval
	if json.Unmarshal(data, &a) != nil || !matchesApproval(a, input.ids) || a.Status == nil || !a.Status.ExpiresAt.After(s.reviewTime()) ||
		input.planMatch != "" && input.planMatch != digestETag(a.Spec.PlanDigest) {
		return nil
	}
	var out strings.Builder
	switch a.Status.Phase {
	case client.ApprovalStatusPhasePending:
		if input.planMatch != "" {
			return nil
		}
		fmt.Fprintf(&out, "\n%s\ncodename plan show %s -o json\n",
			s.message("Ask the requester to show the plan. Verify the target, diff, risk, plan ID and digest.",
				"요청자에게 계획을 받아 대상, 변경 내용, 위험, 계획 ID와 다이제스트를 확인하세요."), a.Spec.PlanRef)
		fmt.Fprintln(&out, s.message("Choose one action. Each decision requires fresh MFA.", "한 가지를 선택하세요. 결정할 때마다 새 MFA가 필요합니다."))
		for _, decision := range []string{"approve", "deny"} {
			fmt.Fprintf(&out, "codename approval %s %s --org-id %s --plan-digest %s\n", decision, a.Metadata.Uid, *a.Metadata.Org, a.Spec.PlanDigest)
		}
	case client.ApprovalStatusPhaseDenied, client.ApprovalStatusPhaseExpired, client.ApprovalStatusPhaseConsumed:
		return nil
	case client.ApprovalStatusPhaseApproved:
		fmt.Fprintf(&out, "\n%s\ncodename plan show %s\ncodename plan apply %s --plan-digest %s --approval-ref %s\n",
			s.message("The original requester can now review and apply the same plan before it expires.",
				"원래 요청자가 만료 전에 같은 계획을 다시 검토하고 적용하세요."), a.Spec.PlanRef, a.Spec.PlanRef, a.Spec.PlanDigest, a.Metadata.Uid)
	}
	_, err := fmt.Fprint(s.Stdout, out.String())
	return err
}

func (s *session) showRelease(data []byte, guard protector, ids []client.UID) error {
	if err := s.show(data, guard); err != nil || aiCredential(guard) || len(ids) != 5 {
		return err
	}
	var release client.Release
	if json.Unmarshal(data, &release) != nil || release.Kind != "Release" || release.Metadata.Org != ids[0] ||
		release.Metadata.Project != ids[1] || release.Metadata.Environment != ids[2] || release.Metadata.Uid != ids[4] ||
		release.Status == nil || release.Status.Placements == nil {
		return nil
	}
	var commands strings.Builder
	for _, state := range *release.Status.Placements {
		revision := state.RollbackRevision
		if revision == nil {
			revision = state.LastHealthyRevision
		}
		if revision == nil || !nonzeroID(*revision) || !nonzeroID(state.PlacementRef) ||
			state.ActiveRevision != nil && *revision == *state.ActiveRevision {
			continue
		}
		fmt.Fprintf(&commands, "codename release rollback %s --placement-id %s --revision-id %s --dry-run --org %s --project %s --environment %s\n",
			ids[3], state.PlacementRef, *revision, ids[0], ids[1], ids[2])
	}
	if commands.Len() == 0 {
		return nil
	}
	_, err := fmt.Fprintf(s.Stdout, "\n%s\n%s", s.message("Preview rollback for one placement at a time.", "한 번에 배치 하나씩 복귀 계획을 검토하세요."), commands.String())
	return err
}
