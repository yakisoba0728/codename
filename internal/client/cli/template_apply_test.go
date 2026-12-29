package cli_test

import (
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestTemplateApplyRejectsUnexpectedOrUnreviewedPlans(t *testing.T) {
	for name, change := range map[string]func(*client.ChangePlan){
		"wrong scope":    func(plan *client.ChangePlan) { plan.Metadata.Project = plan.Metadata.Org },
		"wrong subject":  func(plan *client.ChangePlan) { plan.Spec.SubjectRef.Kind = "Application" },
		"unrelated name": func(plan *client.ChangePlan) { plan.Status.Diff[0].Path = "/Application/other" },
		"replace":        func(plan *client.ChangePlan) { plan.Status.Diff[0].Change = "replace" },
		"another resource": func(plan *client.ChangePlan) {
			plan.Status.Diff = append(plan.Status.Diff, client.PlanDifference{Change: "add", Path: "/Route/public"})
		},
		"destructive": func(plan *client.ChangePlan) { plan.Status.Irreversible = true },
		"expired":     func(plan *client.ChangePlan) { plan.Status.ExpiresAt = templateNow },
		"denied":      func(plan *client.ChangePlan) { plan.Status.Phase = client.ChangePlanStatusPhaseDenied },
	} {
		t.Run(name, func(t *testing.T) {
			f := newTemplateAPI(t)
			change(&f.actor.plan)
			if exit, _, _ := f.run("apply", "postgresql", "--yes"); exit == 0 || len(f.actor.applied) != 0 {
				t.Fatal("accepted unsafe plan")
			}
		})
	}
	for _, flags := range [][]string{
		{"--idempotency-key", planKey, "--plan-digest", "sha256:" + strings.Repeat("d", 64), "--yes"},
		{"--plan-digest", "sha256:" + strings.Repeat("ab", 32), "--yes"},
		{"--approval-ref", formApp, "--yes"},
		{"--from-stdin", "--yes"},
		{"--request-file", "never-open.json", "--yes"},
		{"--non-interactive"},
	} {
		f := newTemplateAPI(t)
		if exit, _, _ := f.run("apply", "postgresql", flags...); exit == 0 || len(f.actor.applied) != 0 {
			t.Fatalf("unexpected apply with %v", flags)
		}
	}
}

func TestTemplateApplyRechecksStateAfterReview(t *testing.T) {
	for name, change := range map[string]func(*templateAPI){
		"expired report": func(f *templateAPI) { f.now = templateNow.Add(work.TemplateTargetLifetime) },
		"changed generation": func(f *templateAPI) {
			path := "/placement-groups/" + formGroup
			f.replies[path] = strings.Replace(f.replies[path], `"generation":7`, `"generation":8`, 1)
		},
		"rotated runtime reference": func(f *templateAPI) {
			f.replies["/secret-refs/"+templateURL] = templateSecretResponse(templateURL, formApp)
		},
		"revoked agent": func(f *templateAPI) {
			path := "/agents/" + templateAgent
			f.replies[path] = strings.Replace(f.replies[path], `"Unknown"`, `"Decommissioned"`, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTemplateAPI(t)
			confirmed := false
			f.onConfirm = func() { confirmed = true; change(f) }
			if exit, _, _ := f.run("apply", "umami"); exit == 0 || !confirmed || len(f.actor.applied) != 0 {
				t.Fatal("skipped fresh state check after confirmation")
			}
		})
	}
}

func TestTemplateApplyKeepsApprovalsAndProofBinding(t *testing.T) {
	f := newTemplateAPI(t)
	f.actor.plan.Status.Phase = client.ChangePlanStatusPhaseAwaitingApproval
	exit, out, notes := f.run("apply", "umami", "--yes")
	if exit == 0 || len(f.actor.applied) != 0 || !strings.Contains(out, "AwaitingApproval") || !strings.Contains(notes, "--idempotency-key "+f.keys[0]) ||
		!strings.Contains(notes, "template apply") || strings.Contains(notes, "codename plan apply") {
		t.Fatalf("unexpected approval hint %d %s %s", exit, out, notes)
	}
	f.actor.plan.Status.Phase = client.ChangePlanStatusPhaseReady
	f.actor.plan.Status.Conditions = []client.Condition{{Type: "ApplyStepUpRequired", Status: "True"}}
	flags := []string{"--idempotency-key", f.keys[0], "--plan-digest", f.actor.plan.Status.Digest, "--yes"}
	if exit, _, _ := f.run("apply", "umami", append(flags, "--non-interactive")...); exit == 0 || len(f.actor.applied) > 0 {
		t.Fatal("missing proof accepted")
	}
	f.onProof = func() {}
	exit, out, notes = f.run("apply", "umami", flags...)
	if exit != 0 || len(f.actor.applied) != 1 || f.actor.applied[0] != stepUpProof || strings.Contains(out+notes, stepUpProof) || strings.Contains(out+notes, "123456") {
		t.Fatalf("normal MFA or proof protection failed %d", exit)
	}
	requireApplyIntents(t, f.actor.plan, f.actor.intents, 1)
}

func TestTemplateApplyStopsAfterSlowMFAAndForAIOrDryRun(t *testing.T) {
	f := newTemplateAPI(t)
	f.actor.plan.Status.Conditions = []client.Condition{{Type: "ApplyStepUpRequired", Status: "True"}}
	f.onProof = func() { f.now = f.now.Add(work.TemplateTargetLifetime) }
	if exit, _, _ := f.run("apply", "uptime-kuma", "--yes"); exit == 0 || len(f.actor.codes) != 1 || len(f.actor.applied) != 0 {
		t.Fatal("did not expire while waiting for MFA")
	}
	for _, ai := range []bool{true, false} {
		api := newTemplateAPI(t)
		args := []string{"--yes"}
		if ai {
			api.token = "cdn_ai_fixture"
		} else {
			args = append(args, "--dry-run")
		}
		exit, out, notes := api.run("apply", "uptime-kuma", args...)
		if exit != 0 || !strings.Contains(out, "ChangePlan") || len(api.actor.applied) != 0 || ai && strings.Contains(notes, "template apply") {
			t.Fatalf("read-only plan changed state %d %s", exit, out)
		}
	}
}

func TestTemplateApplyDoesNotResubmitAnAppliedPlan(t *testing.T) {
	f := newTemplateAPI(t)
	f.actor.plan.Status.Phase = client.ChangePlanStatusPhaseApplied
	f.actor.plan.Status.OperationRef = new(templateID(t, formApp))
	exit, out, _ := f.run("apply", "uptime-kuma", "--idempotency-key", planKey, "--plan-digest", f.actor.plan.Status.Digest, "--yes")
	if exit != 0 || !strings.Contains(out, formApp) || len(f.actor.applied) != 0 {
		t.Fatal("retried plan lost the original operation")
	}
}
