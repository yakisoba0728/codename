package cli_test

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

const restartAppPath = "/api/v1/organizations/" + orgID + "/projects/" + projectID + "/environments/" + envID + "/applications/" + appID

func TestAppStatusExplainsObservedDockerExitAndOffersManualRecovery(t *testing.T) {
	const app = `{"kind":"Application","metadata":{"uid":"` + appID + `","generation":7},"status":{"phase":"Ready","services":[` +
		`{"name":"web","readyReplicas":1,"lastExitCode":137,"oomKilled":true,"restarts":2,"observedAt":"2026-12-20T00:00:00Z"},` +
		`{"name":"job","readyReplicas":0,"lastExitCode":0,"oomKilled":false,"restarts":0},` +
		`{"name":"worker","readyReplicas":0,"lastExitCode":137,"oomKilled":false,"restarts":0},` +
		`{"name":"db","readyReplicas":1,"restarts":0}]}}`
	env := map[string]string{"CODENAME_ORG": orgID, "CODENAME_PROJECT": projectID, "CODENAME_ENVIRONMENT": envID}
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != restartAppPath || r.Method != "GET" {
			t.Errorf("status made an unexpected request: %s %s", r.Method, r.URL.Path)
		}
		respond(w, 200, app)
	}, env)
	got := invoke(t, options, "app", "status", appID, "--lang", "en")
	requireStatus(t, got, 0)
	summary := strings.Join(strings.Fields(got.out), " ")
	for _, want := range []string{"web 1 137 Out of memory (OOM) 2", "job 0 0 Normal exit 0", "worker 0 137 Non-zero exit 0",
		"db 1 - - 0", "codename app logs " + appID + " --service web --limit 100",
		"codename app restart " + appID + " --service web --base-generation 7 --dry-run"} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %q in %q", want, summary)
		}
	}
	if strings.Contains(summary, "--service db") {
		t.Fatal("suggested replacing a healthy service")
	}
	ko := invoke(t, options, "app", "status", appID, "--lang", "ko")
	requireStatus(t, ko, 0)
	if !strings.Contains(ko.out, "메모리 부족 (OOM)") || !strings.Contains(ko.out, "비정상 종료") {
		t.Errorf("missing Korean exit reason: %s", ko.out)
	}
	raw := invoke(t, options, "app", "status", appID, "-o", "json")
	requireStatus(t, raw, 0)
	if !jsonEqual(raw.out, app) {
		t.Fatalf("raw status changed: %s", raw.out)
	}
}

func TestAppRestartUsesReviewedGenerationAndExistingApplyFlow(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	plan := `{"metadata":{"uid":"` + appID + `"},"status":{"digest":"` + digest + `","risk":"change","subjectName":"web","diff":[]}}`
	const expected = `{"baseGeneration":7,"service":"web","placementRef":"` + requestID + `"}`
	var plans, applies atomic.Int32
	var applyKey atomic.Value
	env := map[string]string{"CODENAME_ORG": orgID, "CODENAME_PROJECT": projectID, "CODENAME_ENVIRONMENT": envID}
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case restartAppPath + "/restart/plan":
			plans.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil || !jsonEqual(string(body), expected) || r.Method != "POST" || r.Header.Get("Idempotency-Key") != "same-plan-request" {
				t.Errorf("wrong plan body or key: %s %v", body, err)
			}
			respond(w, 201, plan)
		case planPath + "/apply":
			applies.Add(1)
			checkInlineApply(t, r, digest, &applyKey)
			respond(w, 202, operationJSON("Queued"))
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}, env)
	base := []string{"app", "restart", appID, "--idempotency-key", "same-plan-request", "--no-wait", "-o", "json"}
	run := func(flags ...string) result {
		return invoke(t, options, append(base, flags...)...)
	}
	for _, flags := range [][]string{{"--service", "web"}, {"--base-generation", "0"}, {"--base-generation", "7", "--service", "bad.name"},
		{"--base-generation", "7", "--placement-ref", "not-an-id"}, {"--base-generation", "7", "--from-stdin"}, {"--base-generation", "7", "--request-file", "ignored"}} {
		requireStatus(t, run(flags...), 2)
	}
	if plans.Load() != 0 {
		t.Fatal("ambiguous input reached the plan endpoint")
	}
	flags := []string{"--service", "web", "--base-generation", "7", "--placement-ref", requestID}
	got := run(append(flags, "--dry-run")...)
	requireStatus(t, got, 0)
	if !jsonEqual(got.out, plan) || applies.Load() != 0 {
		t.Fatalf("dry run = %+v", got)
	}
	options.Stdin = strings.NewReader(expected)
	requireStatus(t, run("--from-stdin", "--dry-run"), 0)
	for range 2 {
		requireStatus(t, run(append(flags, "--yes")...), 0)
	}
	if plans.Load() != 4 || applies.Load() != 2 {
		t.Fatalf("plan calls = %d, apply calls = %d", plans.Load(), applies.Load())
	}
}
