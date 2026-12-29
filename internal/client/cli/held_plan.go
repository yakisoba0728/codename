package cli

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/redact"
	"github.com/codename-dev/codename/internal/platform/validate"
)

func (s *session) heldPlanOptions(f *planForm) string {
	generation := f.Int("base-generation", 0, s.message("Reviewed operation generation", "검토한 작업의 세대 번호"))
	resolution := f.String("resolution", "", s.message("Requested decision (retry, skip or rollback)", "복구 결정 (retry, skip 또는 rollback)"))
	reason := f.String("reason", "", s.message("Reason recorded for review, without credentials", "검토 기록에 남길 사유, 기밀 제외"))
	f.read = func(input *request) error {
		if !f.Changed("base-generation") {
			return issue(errcode.CLI001, "required", "--base-generation")
		}
		if *generation < 1 {
			return invalidOption("base-generation")
		}
		decision := client.ResolveHeldOperationPlanResolution(*resolution)
		if !decision.Valid() {
			return invalidOption("resolution")
		}
		if !validResolutionReason(*reason) {
			return invalidOption("reason")
		}
		return input.encodePlan(client.ResolveHeldOperationPlan{
			BaseGeneration: *generation, Resolution: decision, Reason: *reason,
		})
	}
	return `<operation-id> --base-generation 1 --resolution "$RESOLUTION" --reason "$REASON"`
}

func validResolutionReason(reason string) bool {
	const maxRunes = 512
	return strings.TrimSpace(reason) != "" && validate.Text(reason, maxRunes*utf8.UTFMax) == nil &&
		utf8.RuneCountInString(reason) <= maxRunes && (redact.Redactor{}).Text(reason, maxRunes*utf8.UTFMax) == reason
}

func (s *session) showOperation(data []byte, guard protector, link Connection, id client.UID) error {
	if err := s.show(data, guard); err != nil || aiCredential(guard) {
		return err
	}
	var op client.Operation
	if json.Unmarshal(data, &op) != nil || op.Kind != "Operation" || op.Metadata.Uid != id || !nonzeroID(id) ||
		op.Metadata.Generation < 1 || op.Status == nil || op.Status.Phase != client.OperationPhaseHeld ||
		op.Status.Reason == nil || !op.Status.Reason.Valid() {
		return nil
	}
	org := op.Metadata.Org
	if org == nil || !nonzeroID(*org) || link.Organization != "" && !strings.EqualFold(link.Organization, org.String()) {
		return nil
	}
	reason := *op.Status.Reason
	if reason != client.OperationStatusReasonCpHistoryRegressed && !deploymentHold(op.Spec) {
		return nil
	}
	if _, err := fmt.Fprintln(s.Stdout, "\n"+s.heldAdvice(reason)); err != nil || reason == client.OperationStatusReasonCpHistoryRegressed {
		return err
	}
	choices := []string{"skip"}
	if reason != client.OperationStatusReasonPolicyChanged {
		choices = append([]string{"retry"}, choices...)
	}
	if op.Status.ReleaseRef != nil && nonzeroID(*op.Status.ReleaseRef) {
		choices = append(choices, "rollback")
	}
	_, err := fmt.Fprintf(s.Stdout, "%s\n"+`codename operation resolve-held %s --org %s --base-generation %d --resolution "$RESOLUTION" --reason "$REASON" --dry-run`+"\n",
		fmt.Sprintf(s.message("Review the effects, then set RESOLUTION (%s) and REASON. Applying requires MFA. Skip and rollback also require separate approval.",
			"이미 적용된 효과를 확인한 뒤 RESOLUTION(%s)과 검토 사유 REASON을 지정하세요. 적용에는 MFA가 필요합니다. 건너뛰기와 되돌리기에는 별도 승인도 필요합니다."), strings.Join(choices, ", ")),
		id, *org, op.Metadata.Generation)
	return err
}

// Match the operations accepted by LoadScopedHeldDeployment. Other kinds of
// work, such as backup jobs, have their own recovery paths.
func deploymentHold(spec client.OperationSpec) bool {
	switch spec.Type {
	case "planResolveHeldOperation":
		return spec.SubjectRef.Kind == client.SubjectRefKindOperation
	case "planAppDeploy", "planAppRestart", "planAppScale", "planReleaseRollback", "planAppDelete", "planSecretBind", "planSpecApply":
		return spec.SubjectRef.Kind == client.SubjectRefKindApplication
	}
	return false
}

func (s *session) heldAdvice(reason client.OperationStatusReason) string {
	switch reason {
	case client.OperationStatusReasonCpHistoryRegressed:
		return s.message("Control-plane history regressed. Use the host recovery procedure. This hold cannot be resolved remotely.",
			"컨트롤 플레인 이력이 역행했습니다. 호스트 복구 절차로만 해제할 수 있습니다.")
	case client.OperationStatusReasonResultUnknown:
		return s.message("The node's result is unknown. Reconnect the node and check for a final receipt before deciding.",
			"노드의 실행 결과가 불명확합니다. 노드를 다시 연결하고 최종 결과 보고가 도착했는지 먼저 확인하세요.")
	case client.OperationStatusReasonRiskEscalated:
		return s.message("Risk increased after approval. Review the effects and the updated risk before retrying.",
			"승인 뒤 위험도가 높아졌습니다. 재시도 전 변경 영향과 새 위험 등급을 확인하세요.")
	case client.OperationStatusReasonPolicyChanged:
		return s.message("Policy changed. After settling the hold, create a new plan under the current policy.",
			"정책이 바뀌었습니다. 보류를 정리한 뒤 현재 정책에 따라 새 계획을 만드세요.")
	case client.OperationStatusReasonAiDisabled, client.OperationStatusReasonPrincipalRevoked:
		return s.message("The authorization context changed. Review the current policy and the original operator's access.",
			"승인 조건이 바뀌었습니다. 현재 정책과 기존 작업자의 권한을 확인하세요.")
	}
	return ""
}
