package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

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
	now := s.Now
	if now == nil {
		now = time.Now
	}
	if !status.ExpiresAt.After(now()) || !status.Phase.Valid() {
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
		fmt.Fprintf(&out, "%s\ncodename plan show %s\n", s.message("Review this plan again after approval.", "승인 후 같은 계획을 다시 확인하세요."), plan.Metadata.Uid)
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
