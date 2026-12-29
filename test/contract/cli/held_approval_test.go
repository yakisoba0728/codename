package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/codename-dev/codename/internal/platform/requestproof"
)

const (
	heldPlanID      = "00000000-0000-4000-8000-000000000041"
	heldApprovalID  = "00000000-0000-4000-8000-000000000042"
	heldOperationID = "00000000-0000-4000-8000-000000000049"
	heldChildID     = "00000000-0000-4000-8000-000000000050"
	heldPlanPath    = "/api/v1/change-plans/" + heldPlanID
)

var heldDigest = "sha256:" + strings.Repeat("b", 64)

// heldPlanJSON is a person's held rollback plan as the server reports it in the given phase.
func heldPlanJSON(phase, approvals string) string {
	return `{"apiVersion":"codename.example/v1alpha1","kind":"ChangePlan","metadata":{"uid":"` + heldPlanID + `","name":"p","generation":1,` +
		`"resourceVersion":"rv","createdAt":"2026-12-03T00:00:00Z","updatedAt":"2026-12-03T00:00:00Z","org":"` + orgID + `"},` +
		`"spec":{"subjectRef":{"kind":"Operation","uid":"` + heldOperationID + `"}},"status":{"phase":"` + phase + `","observedGeneration":1,` +
		`"conditions":[{"type":"ApplyStepUpRequired","status":"True","reason":"ActionMFARequired","lastTransitionTime":"2026-12-03T00:00:00Z"}],` +
		`"digest":"` + heldDigest + `","diff":[],"impact":"rolling","risk":"sensitive","irreversible":false,"expiresAt":"2026-12-03T00:15:00Z",` +
		`"baseGeneration":1,"requiredApprovals":` + approvals + `}}`
}

type heldApprovalServer struct {
	t                  *testing.T
	phase, approvals   atomic.Value
	steps, applies     atomic.Int32
	creates, planReads atomic.Int32
}

func newHeldApprovalServer(t *testing.T) *heldApprovalServer {
	server := &heldApprovalServer{t: t}
	server.phase.Store("AwaitingApproval")
	server.approvals.Store(`[{"kind":"person","count":1}]`)
	return server
}

func (s *heldApprovalServer) serve(w http.ResponseWriter, r *http.Request) {
	plan := heldPlanJSON(s.phase.Load().(string), s.approvals.Load().(string))
	switch r.Method + " " + r.URL.Path {
	case "POST /api/v1/operations/" + heldOperationID + "/resolve-held/plan":
		s.creates.Add(1)
		respond(w, 201, plan)
	case "GET " + heldPlanPath:
		s.planReads.Add(1)
		respond(w, 200, plan)
	case "POST /api/v1/auth/step-up/challenge":
		s.steps.Add(1)
		var intent struct{ Operation, TargetRef, RequestDigest, OrgRef string }
		digest, err := requestproof.ApplyDigest(heldDigest, heldApprovalID)
		if err != nil || json.NewDecoder(r.Body).Decode(&intent) != nil || intent.Operation != "applyChangePlan" ||
			intent.TargetRef != heldOperationID || intent.OrgRef != orgID || intent.RequestDigest != "sha256:"+digest.String() {
			s.t.Errorf("apply MFA did not bind the operation, plan digest and approval: %+v", intent)
		}
		respond(w, 200, `{"challengeId":"00000000-0000-4000-8000-000000000061","expiresAt":"2026-12-03T00:05:00Z"}`)
	case "POST /api/v1/auth/step-up/verify":
		s.steps.Add(1)
		respond(w, 200, `{"proof":"`+strings.Repeat("p", 43)+`","expiresAt":"2026-12-03T00:01:30Z"}`)
	case "POST " + heldPlanPath + "/apply":
		s.applies.Add(1)
		var input struct{ ApprovalRef string }
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.ApprovalRef != heldApprovalID {
			s.t.Error("apply lost the approved request")
		}
		if s.phase.Load() != "Ready" || r.Header.Get("If-Match") != `"`+heldDigest+`"` || r.Header.Get("Codename-Step-Up") == "" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(403)
			_, _ = fmt.Fprint(w, `{"type":"https://docs.codename.example/problems/E-APPROVAL-001","title":"x","status":403,"code":"E-APPROVAL-001","requestId":"`+requestID+`","retryable":false}`)
			return
		}
		respond(w, 202, `{"metadata":{"uid":"`+heldChildID+`"},"spec":{"planRef":"`+heldPlanID+`"},"status":{"phase":"Queued"}}`)
	default:
		s.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(500)
	}
}

func heldResolutionBody(t *testing.T) string {
	t.Helper()
	body := filepath.Join(t.TempDir(), "body.json")
	if err := os.WriteFile(body, []byte(`{"baseGeneration":1,"resolution":"rollback","reason":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return body
}

// TestHeldResolutionAwaitingApprovalStopsBeforeMFA creates a person's held rollback that another person must approve.
// The CLI keeps the plan, prints its ID and the approvals it needs with the way to resume, and ends with the approval
// exit status without asking for MFA or applying, whether or not a TOTP was supplied.
func TestHeldResolutionAwaitingApprovalStopsBeforeMFA(t *testing.T) {
	server := newHeldApprovalServer(t)
	options := optionsFor(t, server.serve, map[string]string{"CODENAME_ORG": orgID})
	body := heldResolutionBody(t)
	for _, stdin := range []string{"123456\n", ""} {
		args := []string{"operation", "resolve-held", heldOperationID, "--request-file", body, "--yes", "-o", "json", "--non-interactive", "--lang", "en"}
		if stdin != "" {
			args = append(args, "--totp-stdin")
		}
		options.Stdin = strings.NewReader(stdin)
		got := invoke(t, options, args...)
		requireStatus(t, got, 7)
		if !jsonEqual(got.out, heldPlanJSON("AwaitingApproval", `[{"kind":"person","count":1}]`)) {
			t.Fatalf("awaiting plan was not kept on stdout: %q", got.out)
		}
		if !strings.Contains(got.errout, "Plan "+heldPlanID+" awaits approval from 1 other person(s)") ||
			!strings.Contains(got.errout, "codename approval list --org-id "+orgID) ||
			!strings.Contains(got.errout, "--approval-ref") ||
			!strings.Contains(got.errout, "codename plan apply "+heldPlanID+" --plan-digest "+heldDigest) {
			t.Fatalf("awaiting plan did not explain how to resume: %q", got.errout)
		}
	}
	// A server that predates the person requirement still reports AwaitingApproval, which alone stops the apply.
	server.approvals.Store(`[]`)
	options.Stdin = strings.NewReader("123456\n")
	got := invoke(t, options, "operation", "resolve-held", heldOperationID, "--request-file", body, "--totp-stdin", "--yes", "--non-interactive", "--lang", "ko")
	requireStatus(t, got, 7)
	if !strings.Contains(got.out, heldPlanID) || !strings.Contains(got.errout, "계획 "+heldPlanID+"은(는) 다른 사람 1명의 승인을 기다립니다") {
		t.Fatalf("Korean table output lost the plan or its approval notice: stdout=%q stderr=%q", got.out, got.errout)
	}
	if server.steps.Load() != 0 || server.applies.Load() != 0 || server.creates.Load() != 3 {
		t.Fatalf("awaiting plan spent MFA %d times and applied %d times", server.steps.Load(), server.applies.Load())
	}
}

// TestHeldResolutionResumesAfterApproval resumes the kept plan with `plan apply`. Before the approval it stops with
// E-APPROVAL-001 before asking for MFA; once the plan is approved and Ready, the same command proves fresh MFA once
// and applies the same plan.
func TestHeldResolutionResumesAfterApproval(t *testing.T) {
	server := newHeldApprovalServer(t)
	options := optionsFor(t, server.serve, map[string]string{"CODENAME_ORG": orgID})
	args := []string{"plan", "apply", heldPlanID, "--plan-digest", heldDigest, "--approval-ref", heldApprovalID,
		"--totp-stdin", "--yes", "--no-wait", "-o", "json", "--non-interactive"}
	options.Stdin = strings.NewReader("123456\n")
	early := invoke(t, options, args...)
	requireStatus(t, early, 7)
	var problem struct{ Code string }
	if json.Unmarshal([]byte(early.out), &problem) != nil || problem.Code != "E-APPROVAL-001" ||
		!strings.Contains(early.errout, heldPlanID) || server.steps.Load() != 0 || server.applies.Load() != 0 {
		t.Fatalf("early resume spent MFA %d times, applied %d times: %+v", server.steps.Load(), server.applies.Load(), early)
	}

	server.phase.Store("Ready")
	server.approvals.Store(`[]`)
	options.Stdin = strings.NewReader("123456\n")
	resumed := invoke(t, options, args...)
	requireStatus(t, resumed, 0)
	var accepted struct {
		Metadata struct{ UID string }
		Spec     struct{ PlanRef string }
	}
	if json.Unmarshal([]byte(resumed.out), &accepted) != nil || accepted.Metadata.UID != heldChildID || accepted.Spec.PlanRef != heldPlanID ||
		server.steps.Load() != 2 || server.applies.Load() != 1 || server.planReads.Load() != 2 {
		t.Fatalf("approved plan was not resumed once: steps=%d applies=%d %+v", server.steps.Load(), server.applies.Load(), resumed)
	}
}
