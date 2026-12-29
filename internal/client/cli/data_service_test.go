package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/managedpg"
)

const (
	dataClaim     = "00000000-0000-4000-8000-000000000007"
	dataPassword  = "00000000-0000-4000-8000-000000000008"
	dataVersion   = "00000000-0000-4000-8000-000000000009"
	dataOrgPath   = "/api/v1/organizations/" + formOrg
	dataScopePath = dataOrgPath + "/projects/" + formProject + "/environments/" + formEnv
	dataAppPath   = dataScopePath + "/applications/" + formApp
	dataCreate    = "data-service create main --group-id " + formGroup + " --volume-claim-id " + dataClaim + " --password-secret-id " + dataPassword
)

func dataMetadata(name, id string) string {
	return fmt.Sprintf(`{"uid":"%s","name":"%s","generation":7,"org":"%s","project":"%s","environment":"%s"}`, id, name, formOrg, formProject, formEnv)
}

func dataReads(t *testing.T, r *http.Request) string {
	t.Helper()
	switch r.URL.Path {
	case dataScopePath + "/volume-claims/" + dataClaim:
		return `{"kind":"VolumeClaim","metadata":` + dataMetadata("main-pg", dataClaim) + `,"spec":{"size":"20Gi","accessMode":"ReadWriteOnce","serverRef":"` + formTarget + `"}}`
	case dataOrgPath + "/placement-groups/" + formGroup:
		return `{"kind":"PlacementGroup","metadata":` + dataMetadata("primary", formGroup) + `,"spec":{"runtime":"docker","targetRefs":[{"kind":"Server","uid":"` + formTarget + `"}]}}`
	case dataOrgPath + "/secret-refs/" + dataPassword:
		return `{"kind":"SecretRef","metadata":` + dataMetadata("password", dataPassword) + `,"spec":{"key":"PG_MAIN_PASSWORD"},"status":{"phase":"Ready","version":1,"observedGeneration":7,"platformGenerated":false,"purpose":"runtime","versionRef":"` + dataVersion + `"}}`
	}
	t.Fatalf("unexpected read %s", r.URL.Path)
	return ""
}

func TestWorkloadPlansReviewSecretPurposeAndGenerationBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		find, replace string
		allow         bool
	}{
		{`"observedGeneration":7`, `"observedGeneration":6`, false},
		{`"platformGenerated":false`, `"platformGenerated":true`, false},
		{`"purpose":"runtime"`, `"purpose":"backup"`, false},
		{dataVersion, dataPassword, false},
		{`,"purpose":"runtime","versionRef":"` + dataVersion + `"`, "", false},
		{`,"platformGenerated":false,"purpose":"runtime","versionRef":"` + dataVersion + `"`, "", true},
	} {
		api := formAPI{t: t, readOverride: func(r *http.Request) string {
			return strings.Replace(dataReads(t, r), tc.find, tc.replace, 1)
		}}
		exit, _ := api.run(dataCreate)
		if (exit == 0) != tc.allow || (api.body != nil) != tc.allow || strings.Contains(string(api.body), dataVersion) {
			t.Fatalf("incorrect runtime secret selection for %q", tc.find)
		}
	}
}

func TestVolumeCreationAndGrowth(t *testing.T) {
	for _, tc := range []struct {
		line string
		gen  int
		size string
	}{
		{"volume-claim create main-pg --size 20Gi --server-id " + formTarget, 0, "20Gi"},
		{"volume-claim resize main-pg --size 1Ti --claim-id " + dataClaim + " --base-generation 7", 7, "1Ti"},
	} {
		api := formAPI{t: t, readOverride: func(r *http.Request) string { return dataReads(t, r) }}
		exit, out := api.run(tc.line)
		var plan client.SpecPlan
		if exit != 0 || api.postedPath != dataScopePath+"/spec/plan" || json.Unmarshal(api.body, &plan) != nil || len(plan.Documents) != 1 {
			t.Fatalf("could not review claim: %s %s", out, api.body)
		}
		claim, err := plan.Documents[0].AsVolumeClaimDeclaration()
		generation, ok := plan.BaseGenerations["VolumeClaim/main-pg"]
		if err != nil || !ok || generation != tc.gen || claim.Kind != "VolumeClaim" || claim.Spec.Size != tc.size ||
			claim.Spec.ServerRef.String() != formTarget || claim.Spec.AccessMode != "ReadWriteOnce" {
			t.Fatalf("bad claim %s", api.body)
		}
	}
	for _, line := range []string{
		"volume-claim create main-pg --size 8388608Ti --server-id " + formTarget,
		"volume-claim create main-pg --size 01Gi --server-id " + formTarget,
		"volume-claim create main-pg --size 20Gi --server-id " + formTarget + " --server-id " + formTarget,
		"volume-claim resize main-pg --size 19Gi --claim-id " + dataClaim + " --base-generation 7",
		"volume-claim resize main-pg --size 22Gi --claim-id " + dataClaim + " --base-generation 8",
		"volume-claim resize other --size 22Gi --claim-id " + dataClaim + " --base-generation 7",
	} {
		api := formAPI{t: t, readOverride: func(r *http.Request) string { return dataReads(t, r) }}
		if exit, _ := api.run(line); exit == 0 || api.body != nil {
			t.Errorf("unsafe volume change %s", line)
		}
	}
}

func TestGeneratedPasswordIsOnlyInScopedSecretPlan(t *testing.T) {
	var previous string
	for range 2 {
		api := formAPI{t: t}
		exit, out := api.run("data-service password main")
		var secret client.ScopedSecretValuePlan
		if exit != 0 || api.postedPath != dataOrgPath+"/secret-refs/value/plan" || json.Unmarshal(api.body, &secret) != nil ||
			secret.Key != "PG_MAIN_PASSWORD" || secret.Purpose != "runtime" || secret.ProjectRef == nil || secret.ProjectRef.String() != formProject ||
			secret.EnvironmentRef == nil || secret.EnvironmentRef.String() != formEnv || secret.BaseGeneration != 0 || secret.Value == nil ||
			len(*secret.Value) != 43 || *secret.Value == previous || strings.Contains(out, *secret.Value) {
			t.Fatalf("password was not privately planned for the environment, exit %d", exit)
		}
		previous = *secret.Value
		clear(api.body)
	}
}

func storedDatabase(t *testing.T) string {
	t.Helper()
	api := formAPI{t: t, readOverride: func(r *http.Request) string { return dataReads(t, r) }}
	exit, out := api.run(dataCreate)
	var plan client.SpecPlan
	if exit != 0 || api.postedPath != dataScopePath+"/spec/plan" || api.reads != 3 || json.Unmarshal(api.body, &plan) != nil || len(plan.Documents) != 1 {
		t.Fatalf("creation failed, exit %d: %s %s", exit, out, api.body)
	}
	gen, ok := plan.BaseGenerations["Application/main"]
	decl, err := plan.Documents[0].AsApplicationDeclaration()
	raw, marshalErr := json.Marshal(decl.Spec)
	instance, valid := managedpg.Inspect("main", raw)
	if err != nil || marshalErr != nil || !valid || !ok || gen != 0 || decl.Kind != "Application" || instance.VolumeClaimRef.String() != dataClaim ||
		instance.GroupRef.String() != formGroup || instance.Password.String() != dataPassword || instance.Server.String() != formTarget {
		t.Fatalf("invalid generated profile %s", raw)
	}
	return `{"kind":"Application","metadata":` + dataMetadata("main", formApp) + `,"spec":` + string(raw) + `,"status":{"phase":"Ready"}}`
}

func TestDataServicePlansUseStoredCatalogAndGeneration(t *testing.T) {
	app := storedDatabase(t)
	_, digest, err := managedpg.Catalog()[0].PinnedImage()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, path string }{
		{"submit " + formApp + " --registry-id " + formGroup, "artifacts/plan"},
		{"deploy " + formApp + " --base-generation 7", "releases/plan"},
		{"restart " + formApp, "restart/plan"},
	} {
		api := formAPI{t: t, readResult: app}
		exit, out := api.run("data-service " + tc.args)
		body := string(api.body)
		if exit != 0 || api.reads != 1 || api.postedPath != dataAppPath+"/"+tc.path || !strings.Contains(body, `"baseGeneration":7`) ||
			(tc.path != "restart/plan" && !strings.Contains(body, "sha256:"+digest.String())) || strings.Contains(body, dataPassword) {
			t.Fatalf("bad %s plan: %s %s", tc.args, out, api.body)
		}
	}
	api := formAPI{t: t, readResult: app}
	if exit, out := api.invoke("data-service", "status", formApp, "-o", "json"); exit != 0 || !strings.Contains(out, dataPassword) || !strings.Contains(out, dataClaim) || strings.Contains(out, "POSTGRES_PASSWORD") {
		t.Fatalf("incorrect profile status: %s", out)
	}
}

func TestDataServiceRejectsMismatchedScopeOrProfile(t *testing.T) {
	for _, edit := range [][2]string{{formEnv, formTarget}, {"ReadWriteOnce", "ReadWriteMany"}, {"docker", "kubernetes"}, {"Ready", "Pending"}, {`"version":1`, `"version":1,"needsReview":true`}} {
		api := formAPI{t: t, readOverride: func(r *http.Request) string { return strings.ReplaceAll(dataReads(t, r), edit[0], edit[1]) }}
		if exit, _ := api.run(dataCreate); exit == 0 || api.body != nil {
			t.Errorf("submitted invalid %s", edit[0])
		}
	}
	app := storedDatabase(t)
	for _, candidate := range []string{
		strings.ReplaceAll(app, "docker.io", "registry.example.test"),
		strings.ReplaceAll(app, "file", "compat"),
		strings.ReplaceAll(app, formProject, formTarget),
		strings.ReplaceAll(app, `"generation":7`, `"generation":8`),
	} {
		api := formAPI{t: t, readResult: candidate}
		if exit, _ := api.run("data-service deploy " + formApp + " --base-generation 7"); exit == 0 || api.body != nil {
			t.Error("mismatched profile deployed")
		}
	}
	for _, line := range []string{dataCreate + " --from-stdin", dataCreate + " --version 14", "data-service password main --idempotency-key abcdefghijklmnop",
		"data-service deploy " + formApp + " --digest sha256:" + strings.Repeat("1", 64), "data-service deploy " + formApp + " --idempotency-key abcdefghijklmnop"} {
		api := formAPI{t: t}
		if exit, _ := api.run(line); exit == 0 || api.body != nil || api.reads != 0 {
			t.Errorf("accepted %s", line)
		}
	}
}

func TestDataServiceMirrorPreservesTheCatalogDigestAndSelectedRepository(t *testing.T) {
	_, digest, err := managedpg.Catalog()[0].PinnedImage()
	if err != nil {
		t.Fatal(err)
	}
	repo := "registry.example.test/team/postgres"
	image := repo + "@sha256:" + digest.String()
	api := formAPI{t: t, readOverride: func(r *http.Request) string { return dataReads(t, r) }}
	if exit, out := api.run(dataCreate + " --image " + image); exit != 0 || strings.Count(string(api.body), image) != 2 {
		t.Fatalf("mirror missing from reviewed declaration: %s, %s", out, api.body)
	}
	var plan client.SpecPlan
	if err := json.Unmarshal(api.body, &plan); err != nil || len(plan.Documents) != 1 {
		t.Fatal("invalid plan")
	}
	app, err := plan.Documents[0].AsApplicationDeclaration()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(app.Spec)
	if err != nil {
		t.Fatal(err)
	}
	instance, ok := managedpg.Inspect("main", raw)
	if !ok || instance.Release.Image != image {
		t.Fatal("mirror was changed on read")
	}
	for _, candidate := range []string{repo, repo + ":latest", repo + "@sha256:" + strings.Repeat("a", 64),
		strings.Replace(image, "postgres@", "postgres:latest@", 1), "https://" + image,
		strings.Replace(image, repo, "docker.io/library/other", 1)} {
		invalid := formAPI{t: t}
		if exit, _ := invalid.run(dataCreate + " --image " + candidate); exit == 0 || invalid.reads != 0 || invalid.body != nil {
			t.Fatal("invalid mirror reached the API")
		}
	}
}
