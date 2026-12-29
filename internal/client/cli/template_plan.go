package cli

import (
	"context"
	"fmt"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func (s *session) templateOptions(planOnly bool) workloadOptions {
	return func(cmd *cobra.Command, f *planForm) {
		cmd.Example = templateExample(cmd.Name())
		cmd.Long = s.message(
			"Check a signed workload report, the live Docker placement, storage and SecretRefs. Create one private application through the ordinary plan and approval flow. To resume the same plan, repeat its inputs and request key with --plan-digest on template apply. Image submission and deployment are separate.",
			"서명된 노드 관측과 현재 Docker 배치·저장소·시크릿 참조를 확인합니다. 일반 계획과 승인 절차로 비공개 앱 하나를 생성합니다. 같은 계획을 이어가려면 template apply에 같은 입력·요청 키와 --plan-digest를 전달하세요. 이미지 제출과 배포는 별도입니다.")
		s.templateFlags(f)
		f.Var(new(singleSelector), "target-file", s.message("Fresh signed JSON from codename-agent template-target (15 minutes)", "codename-agent template-target으로 얻은 서명 JSON (15분 유효)"))
		if planOnly {
			validate := cmd.Args
			cmd.Args = func(cmd *cobra.Command, args []string) error {
				if err := validate(cmd, args); err != nil {
					return err
				}
				return cmd.Flags().Set("dry-run", "true")
			}
		} else {
			s.addPlanDigestFlags(cmd)
		}
		f.read = func(input *request) error {
			return s.readTemplateRequest(cmd, f, input)
		}
	}
}

func (s *session) readTemplateRequest(cmd *cobra.Command, f *planForm, input *request) error {
	if err := templateMatch(cmd, input); err != nil {
		return err
	}
	name, err := f.name("name")
	if err != nil {
		return err
	}
	install, err := f.templateInstall(name, s.reviewTime())
	if err != nil {
		return err
	}
	report, err := readTemplateTarget(f)
	if err != nil {
		return err
	}
	review := &templateReview{install: install, report: report}
	input.template = review
	input.resolve = func(ctx context.Context, api client.ClientInterface, ids []client.UID, guard protector) (any, error) {
		if len(ids) != 3 {
			return nil, invalidTarget()
		}
		review.scope = [3]client.UID(ids)
		l := workloadLookup{api, ids, s.language, guard}
		refs, err := review.inspect(ctx, l, s.reviewTime())
		if err != nil {
			return nil, err
		}
		review.references = refs
		if _, err := review.verify(s.reviewTime()); err != nil {
			return nil, err
		}
		return install.plan()
	}
	return nil
}

// Replaying the same specification with the same request key retrieves the
// original plan and current approval state. Never infer a supplied review
// digest from that response or apply a different plan on key expiration.
func templateMatch(cmd *cobra.Command, input *request) error {
	flags := cmd.Flags()
	if !flags.Changed("plan-digest") && !flags.Changed("if-match") {
		if flags.Changed("approval-ref") {
			return issue(errcode.CLI001, "required", "--plan-digest")
		}
		return nil
	}
	if !flags.Changed("idempotency-key") {
		return issue(errcode.CLI001, "required", "--idempotency-key")
	}
	match, err := reviewedPlanMatch(cmd)
	input.planMatch = match
	return err
}

func (r *templateReview) matchesPlan(plan client.ChangePlan) bool {
	m, ref, status := plan.Metadata, plan.Spec.SubjectRef, plan.Status
	if plan.Kind != "ChangePlan" || m.Org == nil || *m.Org != r.scope[0] ||
		m.Project == nil || *m.Project != r.scope[1] || m.Environment == nil || *m.Environment != r.scope[2] ||
		ref.Kind != client.SubjectRefKindEnvironment || ref.Uid != r.scope[2] || status == nil ||
		status.Irreversible || status.Risk == client.RiskDestructive || len(status.Diff) != 1 {
		return false
	}
	diff := status.Diff[0]
	return diff.Change == "add" && diff.Path == "/Application/"+r.install.name
}

func (s *session) templateResponse(ctx context.Context, cmd *cobra.Command, api client.ClientInterface, link Connection, data []byte, input request, guard protector) (bool, error) {
	plan, err := reviewedPlan(data, link.Organization)
	if err != nil {
		return true, err
	}
	if !input.template.matchesPlan(plan) || input.planMatch != "" && input.planMatch != planMatch(plan) {
		return true, issue(errcode.PLAN001, "template.review", "")
	}
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	readOnly := dryRun || aiCredential(guard)
	if plan.Status.Phase == client.ChangePlanStatusPhaseApplied && plan.Status.OperationRef != nil && nonzeroID(*plan.Status.OperationRef) {
		if !readOnly && waitsForApply(cmd) {
			return true, s.followAccepted(ctx, cmd, api, link, *plan.Status.OperationRef, guard, nil)
		}
		return true, s.show(data, guard)
	}
	if !validFirstPlan(plan, input.ids, s.reviewTime()) {
		return true, issue(errcode.PLAN001, "template.review", "")
	}
	if !readOnly && !awaitingApproval(plan) {
		return false, nil
	}
	if err := s.show(data, guard); err != nil {
		return true, err
	}
	if !aiCredential(guard) {
		s.templateResume(cmd, plan, input)
	}
	if !readOnly {
		entry, _ := errcode.Lookup(errcode.APPROVAL001)
		return true, exitStatus(entry.CLIExit)
	}
	return true, nil
}

func (s *session) templateResume(cmd *cobra.Command, plan client.ChangePlan, input request) {
	if awaitingApproval(plan) {
		s.approvalReview(s.Stderr, plan)
	}
	_, _ = fmt.Fprintf(s.Stderr, s.message("Review %s. Resume with template apply using the same inputs, a fresh report and --plan-digest %s",
		"계획 %s 검토 후 같은 입력과 새 관측 파일로 template apply를 실행하세요. --plan-digest %s"), plan.Metadata.Uid, plan.Status.Digest)
	if cmd.Flags().Changed("idempotency-key") {
		_, _ = fmt.Fprintln(s.Stderr, s.message(" and the same --idempotency-key.", " 및 동일한 --idempotency-key를 사용하세요."))
	} else {
		// This value is a freshly generated request identifier. Never echo a
		// user-supplied key, path or secret input in the resume hint.
		_, _ = fmt.Fprintln(s.Stderr, " --idempotency-key "+input.planKey)
	}
}

// Run after user confirmation and any proof collection. Even a slow proof
// prompt must not let an expired report or a rotated reference slip through.
func (s *session) recheckTemplate(ctx context.Context, api client.ClientInterface, guard protector, r *templateReview, plan client.ChangePlan) error {
	l := workloadLookup{api, r.scope[:], s.language, guard}
	refs, err := r.inspect(ctx, l, s.reviewTime())
	if err != nil {
		return err
	}
	now := s.reviewTime()
	if refs != r.references || !plan.Status.ExpiresAt.After(now) {
		return issue(errcode.PLAN001, "template.review", "")
	}
	_, err = r.verify(now)
	return err
}
