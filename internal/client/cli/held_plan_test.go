package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestHeldResolutionCommands(t *testing.T) {
	args := []string{"operation", "resolve-held", formTarget, "--dry-run", "--output", "json"}
	for _, resolution := range []string{"retry", "skip", "rollback"} {
		api := formAPI{t: t}
		reason := strings.Repeat("가", 512)
		exit, out := api.invoke(append(args, "--base-generation", "8", "--resolution", resolution, "--reason", reason)...)
		var plan client.ResolveHeldOperationPlan
		if exit != 0 || api.reads != 0 || !strings.HasSuffix(api.postedPath, "/"+formTarget+"/resolve-held/plan") ||
			json.Unmarshal(api.body, &plan) != nil || plan.Reason != reason || plan.BaseGeneration != 8 || string(plan.Resolution) != resolution {
			t.Fatalf("wrong plan %s: %d %s", resolution, exit, out)
		}
	}
	for _, options := range [][]string{
		{"--resolution", "retry", "--reason", "missing generation"},
		{"--base-generation", "0", "--resolution", "skip", "--reason", "invalid generation"},
		{"--base-generation", "2", "--resolution", "force", "--reason", "unsupported"},
		{"--base-generation", "2", "--resolution", "skip", "--reason", "  "},
		{"--base-generation", "2", "--resolution", "skip", "--reason", strings.Repeat("가", 513)},
		{"--base-generation", "2", "--resolution", "retry", "--reason", "cdn_step_synthetic"},
		{"--base-generation", "2", "--resolution", "retry", "--reason", "abc\nxyz"},
		{"--base-generation", "2", "--resolution", "rollback", "--reason", "approved", "--from-stdin"},
	} {
		api := formAPI{t: t}
		if exit, out := api.invoke(append(args, options...)...); exit == 0 || api.body != nil || api.reads != 0 || strings.Contains(out, "cdn_step_synthetic") {
			t.Fatalf("invalid input accepted or disclosed: %s", out)
		}
	}
}

func TestHeldAdviceFollowsOnlyTheSelectedOperation(t *testing.T) {
	data := `{"kind":"Operation","metadata":{"org":"` + formOrg + `","uid":"` + formTarget + `","generation":5},"spec":{"type":"planAppDeploy","subjectRef":{"kind":"Application"}},"status":{"phase":"Held","reason":"result-unknown"}}`
	cmd := "codename operation resolve-held " + formTarget + " --org " + formOrg + " --base-generation 5"
	for _, test := range []struct {
		raw    string
		action bool
		advice string
	}{
		{data, true, "final receipt"},
		{data, true, "RESOLUTION (retry, skip)"},
		{strings.Replace(data, "result-unknown", "policy-changed", 1), true, "RESOLUTION (skip)"},
		{strings.Replace(data, `"reason":`, `"releaseRef":"`+formApp+`","reason":`, 1), true, "RESOLUTION (retry, skip, rollback)"},
		{strings.Replace(data, "planAppDeploy", "planBackup", 1), false, ""},
		{strings.Replace(data, "Application", "Backup", 1), false, ""},
		{strings.Replace(data, "result-unknown", "risk-escalated", 1), true, "Risk increased"},
		{strings.Replace(data, "result-unknown", "cp-history-regressed", 1), false, "host recovery"},
		{strings.Replace(data, "Held", "PartiallyApplied", 1), false, ""},
		{strings.Replace(data, formTarget, formApp, 1), false, ""},
		{strings.Replace(data, formOrg, formApp, 1), false, ""},
		{strings.Replace(data, "result-unknown", "unknown", 1), false, ""},
	} {
		api := formAPI{t: t, readResult: test.raw}
		exit, out := api.invoke("operation", "show", formTarget, "--lang", "en")
		if exit != 0 || strings.Contains(out, cmd) != test.action || !strings.Contains(out, test.advice) || api.body != nil {
			t.Fatalf("unexpected hold advice: %s", out)
		}
	}
	api := formAPI{t: t, readResult: data}
	if exit, out := api.invoke("operation", "show", formTarget, "--output", "json"); exit != 0 || !json.Valid([]byte(out)) || strings.Contains(out, cmd) {
		t.Fatalf("unexpected JSON: %s", out)
	}
}
