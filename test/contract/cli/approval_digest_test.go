package cli_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const approvalPath = "/api/v1/organizations/" + orgID + "/approvals/" + heldApprovalID

func approvalJSON(phase string) string {
	return `{"kind":"Approval","metadata":{"org":"` + orgID + `","project":"` + projectID + `","environment":"` + envID +
		`","uid":"` + heldApprovalID + `"},"spec":{"planRef":"` + heldPlanID + `","planDigest":"` + heldDigest +
		`"},"status":{"phase":"` + phase + `","expiresAt":"2026-12-03T00:15:00Z"}}`
}

func approvalTime() time.Time { return time.Date(2026, 12, 3, 0, 1, 0, 0, time.UTC) }

func TestApprovalReviewCommands(t *testing.T) {
	var reply atomic.Value
	pending := approvalJSON("Pending")
	reply.Store(pending)
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("review sent %s", r.Method)
		}
		if r.URL.Path == "/api/v1/organizations/"+orgID+"/approvals" {
			respond(w, 200, `{"items":[`+pending+`]}`)
			return
		}
		if r.URL.Path != approvalPath {
			t.Errorf("unexpected review request %s", r.URL.Path)
		}
		respond(w, 200, reply.Load().(string))
	}, map[string]string{"CODENAME_ORG": orgID})
	options.Now = approvalTime
	list := invoke(t, options, "approval", "list")
	requireStatus(t, list, 0)
	if !strings.Contains(list.out, heldApprovalID) || !strings.Contains(list.out, heldPlanID) || !strings.Contains(list.out, heldDigest) {
		t.Fatalf("cannot locate the approval for a reviewed plan: %s", list.out)
	}
	show := func(flags ...string) string {
		t.Helper()
		got := invoke(t, options, append([]string{"approval", "show", heldApprovalID}, flags...)...)
		requireStatus(t, got, 0)
		return got.out
	}
	for _, format := range []string{"json", "yaml"} {
		if out := show("-o", format); strings.Contains(out, "codename ") || format == "json" && !jsonEqual(out, pending) {
			t.Fatalf("changed %s output: %s", format, out)
		}
	}
	checkApprovalHints(t, &reply, show)
	for _, invalid := range []string{
		approvalJSON("Denied"), approvalJSON("Expired"), approvalJSON("Consumed"),
		strings.Replace(pending, orgID, appID, 1), strings.Replace(pending, heldApprovalID, appID, 1),
		strings.Replace(pending, heldDigest, "sha256:short", 1), strings.Replace(pending, heldPlanID, "", 1),
		strings.Replace(approvalJSON("Approved"), "00:15:00Z", "00:01:00Z", 1),
	} {
		reply.Store(invalid)
		if out := show(); strings.Contains(out, "codename ") {
			t.Fatalf("offered a command for an unusable approval: %s", out)
		}
	}
}

func checkApprovalHints(t *testing.T, reply *atomic.Value, show func(...string) string) {
	t.Helper()
	pending := approvalJSON("Pending")
	for _, lang := range []string{"ko", "en"} {
		reply.Store(pending)
		out := show("--lang", lang)
		want := heldApprovalID + " --org-id " + orgID + " --plan-digest " + heldDigest
		if !strings.Contains(out, "codename plan show "+heldPlanID) || !strings.Contains(out, "codename approval approve "+want) ||
			!strings.Contains(out, "codename approval deny "+want) || strings.Contains(out, "codename plan apply") {
			t.Fatalf("unusable pending guidance: %s", out)
		}
		reply.Store(approvalJSON("Approved"))
		out = show("--lang", lang)
		if !strings.Contains(out, "codename plan apply "+heldPlanID+" --plan-digest "+heldDigest+" --approval-ref "+heldApprovalID) ||
			strings.Contains(out, "codename approval approve") || strings.Contains(out, "--yes") {
			t.Fatalf("unusable approved guidance: %s", out)
		}
	}
}

func TestApprovalRejectsInvalidOrUnreviewedDigestBeforeMFA(t *testing.T) {
	var reads atomic.Int32
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != approvalPath {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
			return
		}
		reads.Add(1)
		respond(w, 200, approvalJSON("Pending"))
	}, map[string]string{"CODENAME_ORG": orgID})
	options.Now = approvalTime
	options.ReadTOTP = func(context.Context) (string, error) { t.Fatal("requested MFA for unreviewed input"); return "", nil }
	etag := `"` + heldDigest + `"`
	for _, decision := range []string{"approve", "deny"} {
		args := []string{"approval", decision, heldApprovalID}
		for _, flags := range [][]string{
			nil, {"--plan-digest="}, {"--plan-digest", "sha256:short"}, {"--plan-digest", etag},
			{"--plan-digest", "sha256:" + strings.Repeat("0", 64)}, {"--if-match", `"sha256:` + strings.Repeat("0", 64) + `"`},
			{"--plan-digest", strings.ToUpper(heldDigest)}, {"--plan-digest", heldDigest + "\n"},
			{"--if-match", heldDigest}, {"--if-match", "W/" + etag}, {"--if-match", "*"},
			{"--if-match", etag, "--plan-digest", heldDigest}, {"--plan-digest", heldDigest, "--if-match="},
		} {
			got := invoke(t, options, append(args, flags...)...)
			requireStatus(t, got, 2)
			if !strings.Contains(got.errout, "E-CLI-001") || reads.Load() != 0 {
				t.Fatalf("invalid digest reached the server: %v %+v", flags, got)
			}
		}
		got := invoke(t, options, append(args, "--plan-digest", "sha256:"+strings.Repeat("c", 64))...)
		requireStatus(t, got, 5)
		if !strings.Contains(got.errout, "E-PLAN-001") || reads.Swap(0) != 1 {
			t.Fatalf("did not compare the reviewed digest with the approval: %+v", got)
		}
	}
}

func TestApprovalDecisionBindsReviewedDigest(t *testing.T) {
	etag := `"` + heldDigest + `"`
	proof := strings.Repeat("p", 43)
	for _, tc := range []struct{ action, phase, flag, value string }{
		{"approve", "Approved", "--plan-digest", heldDigest},
		{"deny", "Denied", "--plan-digest", heldDigest},
		{"approve", "Approved", "--if-match", etag},
		{"deny", "Denied", "--if-match", etag},
	} {
		t.Run(tc.action+tc.flag, func(t *testing.T) {
			var calls approvalFlow
			options := optionsFor(t, calls.handler(t, tc.action, tc.phase, proof, etag), map[string]string{"CODENAME_TOKEN": canary})
			options.Now = approvalTime
			prompts := 0
			options.ReadTOTP = func(context.Context) (string, error) { prompts++; return "123456", nil }
			got := invoke(t, options, "approval", tc.action, heldApprovalID, "--org-id", orgID, tc.flag, tc.value)
			requireStatus(t, got, 0)
			if calls.reads.Load() != 1 || calls.challenges.Load() != 1 || calls.verifies.Load() != 1 || prompts != 1 || calls.decisions.Load() != 1 {
				t.Fatal("expected one approval read, fresh MFA and decision")
			}
			apply := "codename plan apply " + heldPlanID + " --plan-digest " + heldDigest + " --approval-ref " + heldApprovalID
			if strings.Contains(got.out, apply) != (tc.action == "approve") || strings.Contains(got.out+got.errout, proof) {
				t.Fatalf("unexpected decision output: %+v", got)
			}
		})
	}
}

type approvalFlow struct {
	reads, challenges, verifies, decisions atomic.Int32
}

func (c *approvalFlow) handler(t *testing.T, action, phase, proof, etag string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + approvalPath:
			c.reads.Add(1)
			respond(w, 200, approvalJSON("Pending"))
		case "POST /api/v1/auth/step-up/challenge":
			c.challenges.Add(1)
			var intent struct{ Operation, TargetRef, RequestDigest, OrgRef, ProjectRef, EnvironmentRef string }
			if json.NewDecoder(r.Body).Decode(&intent) != nil || intent.Operation != action+"Approval" ||
				intent.TargetRef != heldApprovalID || intent.RequestDigest != heldDigest || intent.OrgRef != orgID ||
				intent.ProjectRef != projectID || intent.EnvironmentRef != envID {
				t.Errorf("incorrect approval MFA binding: %+v", intent)
			}
			respond(w, 200, `{"challengeId":"`+requestID+`","expiresAt":"2026-12-03T00:05:00Z"}`)
		case "POST /api/v1/auth/step-up/verify":
			c.verifies.Add(1)
			var input struct{ Totp, ChallengeID string }
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Totp != "123456" || input.ChallengeID != requestID {
				t.Error("wrong verification input")
			}
			respond(w, 200, `{"proof":"`+proof+`","expiresAt":"2026-12-03T00:02:00Z"}`)
		case "POST " + approvalPath + "/" + action:
			c.decisions.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "{}" || r.Header.Get("If-Match") != etag ||
				r.Header.Get("Codename-Step-Up") != proof || r.Header.Get("Idempotency-Key") == "" {
				t.Error("decision lost the reviewed ETag, proof, request key or default body")
			}
			respond(w, 200, approvalJSON(phase))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}
}

func TestApprovalDigestWithExistingProofAndReason(t *testing.T) {
	const reason = `{"reason":"reviewed change"}`
	bodyPath := filepath.Join(t.TempDir(), "decision.json")
	if err := os.WriteFile(bodyPath, []byte(reason), 0o600); err != nil {
		t.Fatal(err)
	}
	proof := strings.Repeat("q", 43)
	var calls atomic.Int32
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != approvalPath+"/deny" || err != nil || string(body) != reason ||
			r.Header.Get("If-Match") != `"`+heldDigest+`"` || r.Header.Get("Codename-Step-Up") != proof {
			t.Error("explicit proof, reason or reviewed digest was lost")
		}
		respond(w, 200, approvalJSON("Denied"))
	}, map[string]string{"CODENAME_ORG": orgID})
	options.Stdin = strings.NewReader(proof + "\n")
	got := invoke(t, options, "approval", "deny", "--approval-id", heldApprovalID, "--plan-digest", heldDigest,
		"--request-file", bodyPath, "--step-up-stdin", "--non-interactive", "-o", "json")
	requireStatus(t, got, 0)
	if calls.Load() != 1 || !jsonEqual(got.out, approvalJSON("Denied")) || strings.Contains(got.errout, proof) {
		t.Fatalf("unexpected explicit-proof result: %+v", got)
	}
}
