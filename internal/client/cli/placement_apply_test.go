package cli_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestPlacementApplyInSelectedEnvironment(t *testing.T) {
	pages := []string{`{"items":[` + serverItem("node-2", formTarget, `"workload","edge"`) + `,` +
		serverItem("edge-1", formGroup, `"edge"`) + `]}`}
	const path = "/api/v1/organizations/" + formOrg + "/projects/" + formProject + "/environments/" + formEnv + "/spec/plan"
	for _, tc := range []struct {
		name, edge string
		count      int
	}{
		{"node-2", formTarget, 1}, {"edge-1", formGroup, 2},
	} {
		api := formAPI{t: t, serverPages: pages}
		exit, out := api.run("placement-group apply --name primary --region east --base-generation 5 --server-name node-2 --edge-server-name " + tc.name)
		var plan client.SpecPlan
		if exit != 0 || api.postedPath != path || api.reads != 1 || json.Unmarshal(api.body, &plan) != nil ||
			len(plan.Documents) != 1 || len(plan.BaseGenerations) != 1 || plan.BaseGenerations["PlacementGroup/primary"] != 5 {
			t.Fatalf("unexpected environment plan: %d %s %s %s", exit, api.postedPath, out, api.body)
		}
		d, err := plan.Documents[0].AsPlacementGroupDeclaration()
		if err != nil || d.Kind != "PlacementGroup" || d.Metadata.Name != "primary" || d.Spec.Runtime != "docker" ||
			d.Spec.EdgeServerRef == nil || d.Spec.EdgeServerRef.String() != tc.edge || d.Spec.Region == nil || *d.Spec.Region != "east" {
			t.Fatalf("invalid group declaration: %s", api.body)
		}
		refs := d.Spec.TargetRefs
		if len(refs) != tc.count || refs[0].Uid.String() != formTarget || refs[len(refs)-1].Uid.String() != tc.edge {
			t.Fatalf("incorrect targets: %+v", refs)
		}
	}
}

func TestPlacementApplyChecksCombinedTargetLimit(t *testing.T) {
	ids := make([]string, 100)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", 100+i)
	}
	command := "placement-group apply --name primary --server-id " + strings.Join(ids, ",") + " --edge-server-id "
	api := formAPI{t: t}
	if code, out := api.run(command + formGroup); code != 2 || api.postedPath != "" {
		t.Fatalf("extra target: %d %s", code, out)
	}
	if code, out := api.run(command + ids[5]); code != 0 || api.postedPath == "" {
		t.Fatalf("dual role: %d %s", code, out)
	}
}
