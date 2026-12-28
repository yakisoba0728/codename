package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

const (
	groupCommand = "placement-group set --name primary "
	planKey      = "abcdefghijklmnopqrstuvwx"
	zeroUUID     = "00000000-0000-0000-0000-000000000000"
)

func (f *formAPI) readServerPage(r *http.Request) string {
	f.t.Helper()
	query := "pageSize=100"
	if f.reads > 1 {
		query += fmt.Sprintf("&pageToken=page%d", f.reads)
	}
	if f.reads > len(f.serverPages) || r.URL.Path != "/api/v1/organizations/"+formOrg+"/servers" ||
		r.URL.Query().Encode() != query || r.Header.Get("Idempotency-Key") != "" || r.Header.Get("Accept-Language") == "" {
		f.t.Fatalf("unexpected server lookup #%d: %s", f.reads, r.URL)
	}
	return f.serverPages[f.reads-1]
}

func serverItem(name, id, roles string) string {
	return fmt.Sprintf(`{"kind":"Server","metadata":{"org":"%s","name":"%s","uid":"%s"},"spec":{"roles":[%s]}}`, formOrg, name, id, roles)
}

func TestPlacementServerSelectors(t *testing.T) {
	pages := []string{
		`{"items":[` + serverItem("node-10", formProject, `"workload"`) + `,` + serverItem("node-2", formTarget, `"workload"`) + `],"nextPageToken":"page2"}`,
		`{"items":[` + serverItem("edge-1", formGroup, `"edge"`) + `,` + serverItem("node-1", formApp, `"builder","workload","edge"`) + `],"nextPageToken":"page3"}`,
		`{"items":[]}`,
	}
	for _, tc := range []struct{ named, ids string }{
		{"--server-name node-1 --server-name node-2 --edge-server-name edge-1", "--server-id " + formApp + "," + formTarget + " --edge-server-id " + formGroup},
		{"--server-name node-2,node-1", "--server-id " + formTarget + " --server-id " + formApp},
		{"--server-name node-1 --edge-server-id " + formGroup, "--server-id " + formApp + " --edge-server-id " + formGroup},
		{"--server-id " + formTarget + " --edge-server-name edge-1", "--server-id " + formTarget + " --edge-server-id " + formGroup},
		{"--server-name node-1 --edge-server-name node-1", "--server-id " + formApp + " --edge-server-id " + formApp},
	} {
		t.Run(tc.named, func(t *testing.T) {
			byName := formAPI{t: t, serverPages: pages}
			byID := formAPI{t: t}
			cmd := groupCommand + "--region east --base-generation 5 "
			n, out := byName.run(cmd + tc.named)
			i, retry := byID.run(cmd + tc.ids + " --idempotency-key " + planKey)
			path := "/api/v1/organizations/" + formOrg + "/placement-groups/plan"
			if n != 0 || i != 0 || byName.reads != len(pages) || byID.reads != 0 ||
				byName.postedPath != path || byID.postedPath != path || byID.postedKey != planKey ||
				!bytes.Equal(byName.body, byID.body) || !bytes.Contains(byName.body, []byte(`"baseGeneration":5`)) ||
				!bytes.Contains(byName.body, []byte(`"region":"east"`)) {
				t.Fatalf("different plans: %d %s %s / %d %s %s", n, out, byName.body, i, retry, byID.body)
			}
		})
	}
}

func TestPlacementServerMemberLimitAndOrder(t *testing.T) {
	names, ids, items := make([]string, 100), make([]string, 100), make([]string, 100)
	for i := range names {
		names[i] = fmt.Sprintf("node-%d", i)
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i+100)
		items[len(items)-1-i] = serverItem(names[i], ids[i], `"workload"`)
	}
	api := formAPI{t: t, serverPages: []string{
		`{"items":[` + strings.Join(items, ",") + `],"nextPageToken":"page2"}`,
		`{"items":[` + serverItem("edge-1", formGroup, `"edge"`) + `]}`,
	}}
	exit, out := api.run(groupCommand + "--server-name " + strings.Join(names, ",") + " --edge-server-name edge-1")
	var plan client.PlacementGroupPlan
	if exit != 0 || api.reads != 2 || json.Unmarshal(api.body, &plan) != nil || len(plan.Spec.TargetRefs) != len(names) ||
		plan.Spec.EdgeServerRef == nil || plan.Spec.EdgeServerRef.String() != formGroup {
		t.Fatalf("full group: exit %d, %s, %s", exit, api.body, out)
	}
	for i, target := range plan.Spec.TargetRefs {
		if target.Kind != client.TargetRefKindServer || target.Uid.String() != ids[i] {
			t.Fatalf("target %d: got %+v, want server %s", i, target, ids[i])
		}
	}
}

func TestPlacementServerRejectsLocalConflictsBeforeLookup(t *testing.T) {
	names := make([]string, 101)
	for i := range names {
		names[i] = fmt.Sprintf("node-%d", i)
	}
	for _, flags := range []string{
		"", "--edge-server-name edge-1", "--server-name=", "--server-name NODE", "--server-name= --server-name node-1",
		"--server-name node-1 --server-name node-1", "--server-name node-1,node-1",
		"--server-name " + strings.Join(names, ","),
		"--server-name node-1 --server-id " + formTarget, "--server-name node-1 --cluster-id " + formTarget,
		"--cluster-id " + formTarget + " --edge-server-name edge-1", "--cluster-id " + formTarget + " --edge-server-id " + formGroup,
		"--server-name node-1 --edge-server-name edge-1 --edge-server-id " + formGroup,
		"--server-name node-1 --edge-server-name edge-1 --edge-server-name edge-2",
		"--server-name node-1 --edge-server-id " + formGroup + " --edge-server-id " + formApp,
		"--server-name node-1 --edge-server-name=", "--server-name node-1 --edge-server-name Bad",
		"--server-id " + formTarget + "," + formTarget, "--server-id " + zeroUUID, "--server-name node-1 --edge-server-id " + zeroUUID,
		"--server-name node-1 --org-id " + zeroUUID, "--server-name node-1 --region BAD",
		"--server-name node-1 --from-stdin", "--server-name node-1 --request-file group.json",
		"--server-name node-1 --idempotency-key " + planKey,
		"--server-id " + formTarget + " --edge-server-name edge-1 --idempotency-key " + planKey,
	} {
		api := formAPI{t: t}
		if exit, out := api.run(groupCommand + flags); exit != 2 || api.reads != 0 || api.postedPath != "" {
			t.Fatalf("accepted input or contacted API for %q: exit %d, %s", flags, exit, out)
		}
	}
}

func TestPlacementServerLookupFailsClosed(t *testing.T) {
	work := serverItem("node-1", formTarget, `"workload"`)
	edge := serverItem("edge-1", formGroup, `"edge"`)
	other := serverItem("other", formProject, `"builder"`)
	first := `{"items":[` + work + `,` + edge + `],"nextPageToken":"page2"}`
	page := func(items string) string { return `{"items":[` + items + `]}` }
	for _, tc := range []struct {
		name, flags, last, detail string
	}{
		{"duplicate workload", "", page(work), "--server-id"},
		{"duplicate edge", "", page(serverItem("edge-1", formApp, `"edge"`)), "--edge-server-id"},
		{"different names same uid", " --server-name node-2", page(serverItem("node-2", formTarget, `"workload"`)), ""},
		{"wrong org after match", "", page(strings.Replace(other, formOrg, formEnv, 1)), ""},
		{"wrong kind after match", "", page(strings.Replace(other, "Server", "Cluster", 1)), ""},
		{"zero uid", "", page(strings.Replace(other, formProject, zeroUUID, 1)), ""},
		{"missing name", "", page(strings.Replace(other, `"other"`, `""`, 1)), ""},
		{"missing workload", " --server-name node-3", page(serverItem("node-30", formApp, `"workload"`)), "--server-name"},
		{"wrong workload role", " --server-name other", page(other), "--server-name"},
		{"invalid roles", "", page(serverItem("other", formProject, `"workload","workload"`)), ""},
		{"unknown role", "", page(serverItem("other", formProject, `"bogus"`)), ""},
		{"missing roles", "", page(serverItem("other", formProject, "")), ""},
		{"missing items", "", `{}`, ""},
		{"oversized page", "", page(strings.Repeat(other+",", 100) + other), ""},
		{"malformed page", "", `{`, ""},
		{"empty cursor", "", `{"items":[],"nextPageToken":""}`, ""},
		{"bad cursor", "", `{"items":[],"nextPageToken":"bad!"}`, ""},
		{"repeated cursor", "", `{"items":[],"nextPageToken":"page2"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := formAPI{t: t, serverPages: []string{first, tc.last}}
			exit, out := api.run(groupCommand + "--server-name node-1 --edge-server-name edge-1" + tc.flags)
			if exit == 0 || api.postedPath != "" || api.reads != 2 || !strings.Contains(out, tc.detail) {
				t.Fatalf("unsafe lookup: exit %d, %d reads, posted %s, output %s", exit, api.reads, api.body, out)
			}
		})
	}
	for _, item := range []string{
		serverItem("edge-10", formGroup, `"edge"`),
		serverItem("edge-1", formGroup, `"workload"`),
		strings.TrimSuffix(edge, "}") + `,"status":{"phase":"Decommissioned"}}`,
	} {
		api := formAPI{t: t, serverPages: []string{page(item)}}
		if exit, out := api.run(groupCommand + "--server-id " + formTarget + " --edge-server-name edge-1"); exit == 0 || api.postedPath != "" || api.reads != 1 || !strings.Contains(out, "--edge-server-name") {
			t.Fatalf("unexpected edge selection for %s: %s", item, out)
		}
	}
}
