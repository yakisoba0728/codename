package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const appWorkflowStatus = `{"kind":"Application","metadata":{"name":"hello","org":"` + formOrg + `","project":"` + formProject +
	`","environment":"` + formEnv + `","uid":"` + formApp + `","generation":7},` +
	`"spec":{"services":{"web":{},"jobs":{}},"placements":[{"name":"main","service":"web","replicas":2},{"name":"batch","service":"jobs","replicas":1}]},` +
	`"status":{"phase":"Ready","observedGeneration":6,"placements":[{"name":"main","placementRef":"` + formTarget + `"},{"name":"batch","placementRef":"` + formGroup + `"}],` +
	`"services":[{"name":"web","readyReplicas":0,"lastExitCode":137},{"name":"jobs","readyReplicas":1,"lastExitCode":0}]}}`

func TestAppPlacementSelectionAndReviewedRetry(t *testing.T) {
	for _, tc := range []struct{ command, names, ids string }{
		{"app deploy " + formApp + " --revision-id " + formProject, "--placement-name batch --placement-name main", "--placement-id " + formGroup + "," + formTarget},
		{"deploy " + formApp + " --source-sha " + strings.Repeat("c", 40), "--placement-name batch,main", "--placement-id " + formGroup + " --placement-id " + formTarget},
		{"app scale " + formApp + " --replicas 4", "--placement-name main", "--placement-id " + formTarget},
		{"app restart " + formApp + " --service jobs", "--placement-name batch", "--placement-ref " + formGroup},
		{"rollback " + formApp + " --previous", "--placement-name batch --base-generation 7", "--placement-id " + formGroup},
	} {
		t.Run(tc.command, func(t *testing.T) {
			named := formAPI{t: t, readResult: appWorkflowStatus}
			ids := formAPI{t: t}
			n, out := named.run(tc.command + " " + tc.names)
			i, retry := ids.run(tc.command + " " + tc.ids + " --base-generation 7 --idempotency-key " + planKey)
			if n != 0 || i != 0 || named.reads != 1 || ids.reads != 0 || ids.postedKey != planKey ||
				!bytes.Equal(named.body, ids.body) || !bytes.Contains(named.body, []byte(`"baseGeneration":7`)) {
				t.Fatalf("name %d %s %s, ID %d %s %s", n, out, named.body, i, retry, ids.body)
			}
			if strings.Contains(tc.command, "deploy") && !strings.Contains(string(named.body), `"placementRefs":["`+formGroup+`","`+formTarget+`"]`) {
				t.Fatalf("deployment lost flag order: %s", named.body)
			}
		})
	}
	api := formAPI{t: t}
	if exit, out := api.run("app delete " + formApp + " --base-generation 7"); exit != 0 || api.reads != 0 ||
		!strings.HasSuffix(api.postedPath, "/applications/"+formApp+"/delete/plan") || string(api.body) != `{"baseGeneration":7}` {
		t.Fatalf("delete plan %d %s %s", exit, out, api.body)
	}
}

func TestInvalidSelectorsHonorOutputOrder(t *testing.T) {
	for _, args := range [][]string{
		{"app", "restart", "hello", "--service", "web", "--service", "rejected-value", "-o", "json"},
		{"-o", "json", "app", "restart", "hello", "--service", "web", "--service", "rejected-value"},
		{"app", "status", "--app-name=", "--app-name", "rejected-value", "--output=json"},
		{"app", "status", "--app-id", "", "--output=json"},
	} {
		api := formAPI{t: t}
		exit, out := api.invoke(args...)
		if exit != 2 || !json.Valid([]byte(out)) || !strings.Contains(out, "E-CLI-001") ||
			strings.Contains(out, "rejected-value") || api.reads != 0 || api.body != nil {
			t.Errorf("%v: exit %d, reads %d, output %s", args, exit, api.reads, out)
		}
	}
}

func TestAppPlacementRejectsAmbiguityBeforePlanning(t *testing.T) {
	for _, line := range []string{
		"app scale hello --replicas 2 --placement-name main,batch",
		"app restart hello --placement-name main --placement-ref " + formTarget,
		"app restart hello --placement-id " + formTarget + " --placement-id " + formGroup,
		"app restart hello --all --placement-name main",
		"app restart hello --service web --service jobs",
		"deploy hello --revision-id " + formProject + " --revision-id " + formEnv,
		"deploy hello --revision-id " + formProject + " --placement-name main,main",
		"deploy hello --revision-id " + formProject + " --placement-name main,",
		"deploy hello --revision-id " + formProject + " --placement-id " + zeroUUID,
		"rollback " + formApp + " --previous --placement-name main --base-generation 7 --idempotency-key " + planKey,
		"app delete hello --base-generation 0",
		"app delete hello --base-generation 4 --from-stdin",
	} {
		api := formAPI{t: t}
		if exit, out := api.run(line); exit != 2 || api.reads != 0 || api.body != nil {
			t.Fatalf("non-local validation for %s: %d %s", line, exit, out)
		}
	}
	scale := "app scale " + formApp + " --replicas 3"
	for _, tc := range []struct{ line, data string }{
		{scale, strings.Replace(appWorkflowStatus, `,{"name":"batch","placementRef":"`+formGroup+`"}`, "", 1)},
		{scale + " --placement-name missing", appWorkflowStatus},
		{scale + " --placement-name main --base-generation 6", appWorkflowStatus},
		{scale + " --placement-name main", strings.Replace(appWorkflowStatus, formGroup, formTarget, 1)},
		{scale + " --placement-name main", strings.Replace(appWorkflowStatus, `"batch","placementRef"`, `"main","placementRef"`, 1)},
		{"app restart " + formApp + " --service web --placement-name batch", appWorkflowStatus},
	} {
		api := formAPI{t: t, readResult: tc.data}
		if exit, out := api.run(tc.line); exit == 0 || api.reads != 1 || api.body != nil {
			t.Fatalf("unsafe placement for %s: %d %s %s", tc.line, exit, out, api.body)
		}
	}
}

func TestAppNameOnNestedReadsAndFilteredPages(t *testing.T) {
	for _, tc := range []struct{ command, suffix string }{
		{"release show " + formTarget, "/applications/" + formApp + "/releases/" + formTarget},
		{"revision show " + formTarget, "/applications/" + formApp + "/revisions/" + formTarget},
		{"artifact list --page-token resume", "/artifacts"},
		{"assignment list --page-token resume", "/assignments"},
		{"route list --page-token resume", "/routes"},
		{"event list --page-token resume", "/events"},
		{"operation list --phase Held,Failed --phase Queued --page-token resume", "/operations"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			api := formAPI{t: t}
			api.readOverride = func(r *http.Request) string {
				return appLookupReply(t, r, tc.command, tc.suffix)
			}
			if exit, out := api.invoke(strings.Fields(tc.command + " --app-name hello -o json")...); exit != 0 || api.reads != 2 || api.body != nil {
				t.Fatalf("read %d %s", exit, out)
			}
		})
	}
}

func appLookupReply(t *testing.T, r *http.Request, command, suffix string) string {
	t.Helper()
	q := r.URL.Query()
	if strings.HasSuffix(r.URL.Path, "/applications") {
		if q.Get("pageToken") != "" || q.Get("pageSize") != "100" || q.Has("phase") {
			t.Fatalf("list options reached name resolution: %s", r.URL)
		}
		return `{"items":[` + appWorkflowStatus + `]}`
	}
	if !strings.HasSuffix(r.URL.Path, suffix) {
		t.Fatalf("wrong target: %s", r.URL)
	}
	if strings.Contains(command, " list") && (q.Get("applicationRef") != formApp || q.Get("pageToken") != "resume") {
		t.Fatalf("wrong filters: %s", r.URL)
	}
	if strings.HasPrefix(command, "operation") && !slices.Equal(q["phase"], []string{"Held", "Failed", "Queued"}) {
		t.Fatalf("phase filters lost: %s", r.URL)
	}
	return `{"items":[]}`
}

func TestInvalidAppFiltersStayLocal(t *testing.T) {
	for _, line := range []string{
		"release show " + formTarget + " --app-name hello --app-id " + formApp,
		"revision show --app-name hello",
		"artifact list --app-name hello --application-ref " + formApp,
		"operation list --app-name hello --phase Held,broken",
		"event list --app-name hello --app-name other",
		"app list --page-size 101",
		"logs hello --service bad.name",
		"logs hello --from 2026-12-01T09:00:00+09:00 --until 2026-12-01T00:00:00Z",
		"logs hello --from 2026-12-01T00:00:00Z --until 2026-12-02T00:00:01Z",
	} {
		api := formAPI{t: t}
		if exit, out := api.invoke(strings.Fields(line)...); exit != 2 || api.reads != 0 || api.body != nil {
			t.Fatalf("bad query %s: %d %s", line, exit, out)
		}
	}
}

func TestAppTablesPreserveScopeAndLogGaps(t *testing.T) {
	api := formAPI{t: t, readResult: appWorkflowStatus}
	exit, out := api.invoke("app", "status", formApp, "--lang", "en")
	table := strings.Join(strings.Fields(out), " ")
	if exit != 0 || !strings.Contains(table, "main "+formTarget+" web 2") || !strings.Contains(table, "batch "+formGroup+" jobs 1") ||
		!strings.Contains(table, "--service web --base-generation 7 --dry-run --org "+formOrg+" --project "+formProject+" --environment "+formEnv) ||
		strings.Contains(table, "--service jobs") {
		t.Fatalf("status %d %s", exit, out)
	}
	api.readResult = strings.Replace(appWorkflowStatus, formEnv, formProject, 1)
	if exit, out := api.invoke("app", "status", formApp); exit != 0 || strings.Contains(out, "codename app restart") {
		t.Fatalf("cross-scope recovery: %s", out)
	}
	api.readResult = `{"items":[{"kind":"log","service":"web","stream":"runtime","entry":{"text":"\u001b[32mstarted password=hidden","truncated":true}}],` +
		`"gaps":[{"cursor":"gap1","reason":"retention"}],"truncated":true,"cursor":"next"}`
	exit, out = api.invoke("logs", formApp, "--lang", "en")
	if exit != 0 || !strings.Contains(out, "started") || !strings.Contains(out, "retention") || !strings.Contains(out, "gap1") ||
		!strings.Contains(out, "--cursor next") || strings.Contains(out, "hidden") || strings.Contains(out, "\x1b") {
		t.Fatalf("logs %d %s", exit, out)
	}
	exit, out = api.invoke("logs", formApp, "-o", "json")
	if exit != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, `"cursor":"next"`) || strings.Contains(out, "--cursor") {
		t.Fatalf("raw logs %d %s", exit, out)
	}
}
