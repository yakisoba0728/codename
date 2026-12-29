package cli_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/work"
)

func writeCompose(t *testing.T, name, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestComposeValidatesOfflineAndRejectsDroppedSettings(t *testing.T) {
	pin := "sha256:" + strings.Repeat("a", 64)
	t.Setenv("APP_TAG", "inherited-value")
	for _, tc := range []struct{ field, rule string }{
		{"privileged: true", "compose.privilege"},
		{"ports: ['8080:80']", "compose.host-port"},
		{"volumes: ['/host:/data']", "compose.host-mount"},
		{"command: ['private-value']", "compose.image-command"},
		{"restart: always", "compose.restart-policy"},
		{"healthcheck: {test: ['CMD', 'private-value']}", "compose.http-probe-required"},
		{"env_file: ../outside", "compose.file-path"},
		{"environment: {LOG_LEVEL: private-value}", "compose.public-env-required"},
		{"environment: {APP_PASSWORD: private-value}", "compose.use-secret-ref"},
		{"environment: {PUBLIC: '${APP_TAG}'}", "compose.variable"},
	} {
		path := writeCompose(t, "compose.yaml", "services:\n  web:\n    image: registry.example.test/site@"+pin+"\n    expose: [8080]\n    "+tc.field+"\n")
		api := formAPI{t: t}
		exit, out := api.invoke("compose", "validate", "-f", path, "-o", "json")
		if exit == 0 || !strings.Contains(out, tc.rule) || strings.Contains(out, "private-value") || api.reads != 0 || api.body != nil {
			t.Errorf("validation %q returned %d: %s", tc.rule, exit, out)
		}
		exit, out = api.invoke("compose", "plan", "demo", "-f", path, "--group-id", formGroup, "--server-id", formTarget, "-o", "json")
		if exit == 0 || api.reads != 0 || api.body != nil || strings.Contains(out, "private-value") {
			t.Errorf("invalid plan reached the API: %s", tc.rule)
		}
	}
}

func TestComposeRenderForConsole(t *testing.T) {
	path := writeCompose(t, "compose.yaml", `services:
  web:
    image: registry.example.test/team/web@sha256:`+strings.Repeat("a", 64)+`
    expose: [8080]
    environment:
      TOKEN: ${TOKEN}
      MODE: demo-mode
`)
	api := formAPI{t: t}
	target := filepath.Join(filepath.Dir(path), "review.json")
	args := []string{"compose", "render", "shop", "-f", path, "--server-id", formTarget, "--group-id", formGroup,
		"--secret-ref", "TOKEN=" + dataPassword, "--public-env", "MODE", "--generation", "web=7", "--http", "web", "--spec-file", target, "-o", "json"}
	status, out := api.invoke(args...)
	if status != 0 || api.reads != 0 || api.postedPath != "" || strings.Contains(out, dataPassword) || strings.Contains(out, "demo-mode") || !strings.Contains(out, `"referencesChecked":false`) {
		t.Fatalf("offline render failed: %d %s", status, out)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var plan client.SpecPlan
	if json.Unmarshal(body, &plan) != nil || len(plan.Documents) != 1 || plan.BaseGenerations["Application/shop-web"] != 7 ||
		!strings.Contains(string(body), `"MODE":"demo-mode"`) || !strings.Contains(string(body), `"secretRef":"`+dataPassword+`"`) {
		t.Fatal("rendered file is not a bound application specification")
	}
	if status, _ := api.invoke(args...); status == 0 {
		t.Fatal("replaced an existing file")
	}
	if old, err := os.ReadFile(target); err != nil || string(old) != string(body) {
		t.Fatal("existing file changed")
	}
	invalid := filepath.Join(filepath.Dir(path), "invalid.json")
	if status, _ := api.invoke("compose", "render", "shop", "-f", path, "--server-id", formTarget, "--group-id", formGroup, "--spec-file", invalid); status == 0 {
		t.Fatal("unresolved or unreviewed values were exported")
	}
	if _, err := os.Stat(invalid); !os.IsNotExist(err) {
		t.Fatal("partial file left behind")
	}
}

func TestComposeMultiServicePlanPinsEachApplication(t *testing.T) {
	pin := "sha256:" + strings.Repeat("b", 64)
	path := writeCompose(t, "compose.yaml", `services:
  api:
    image: registry.example.test/team/api:${VERSION}
    expose: [8080]
    env_file: service.env
    environment:
      API_TOKEN: ${TOKEN}
    deploy:
      resources:
        limits:
          cpus: '0.25'
          memory: 128m
  worker:
    image: registry.example.test/team/worker@`+pin+`
    expose: [8081]
    volumes: [cache:/cache]
volumes:
  cache: {}
`)
	for name, text := range map[string]string{"versions.env": "VERSION=v1\n", "service.env": "MODE=private-value\n"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	options := []string{"demo", "-f", path, "--env-file", "versions.env", "--public-env", "MODE", "--secret-ref", "TOKEN=" + dataPassword,
		"--volume-claim", "cache=" + dataClaim, "--health-path", "api=/ready", "--digest", "api=" + pin, "--generation", "api=7", "-o", "json"}
	api := formAPI{t: t, readOverride: func(r *http.Request) string { return dataReads(t, r) }}
	exit, out := api.invoke(append([]string{"compose", "validate"}, options...)...)
	if exit != 0 || !strings.Contains(out, `"deployable":true`) || strings.Contains(out, "private-value") || strings.Contains(out, dataPassword) || api.reads != 0 {
		t.Fatalf("bad validation %d %s", exit, out)
	}
	args := append([]string{"compose", "plan"}, options...)
	args = append(args, "--server-id", formTarget, "--group-id", formGroup)
	exit, out = api.invoke(args...)
	var plan client.SpecPlan
	if exit != 0 || api.reads != 3 || api.postedPath != dataScopePath+"/spec/plan" || json.Unmarshal(api.body, &plan) != nil ||
		len(plan.Documents) != 2 || plan.BaseGenerations["Application/demo-api"] != 7 || plan.BaseGenerations["Application/demo-worker"] != 0 {
		t.Fatalf("review failed: %d %s", exit, out)
	}
	checkComposeDeclarations(t, plan, pin)
}

func checkComposeDeclarations(t *testing.T, plan client.SpecPlan, pin string) {
	t.Helper()
	for _, doc := range plan.Documents {
		decl, err := doc.AsApplicationDeclaration()
		if err != nil || len(decl.Spec.Placements) != 1 || len(decl.Spec.Services) != 1 {
			t.Fatal("not a single-service application")
		}
		p := decl.Spec.Placements[0]
		svc := decl.Spec.Services[p.Service]
		if p.Scheduling.ServerRef.String() != formTarget || p.GroupRef.String() != formGroup || p.Replicas != 1 ||
			!strings.HasSuffix(*decl.Spec.Source.Image, pin) || *svc.Image != *decl.Spec.Source.Image {
			t.Fatal("lost approval or pin")
		}
		raw, err := json.Marshal(svc)
		profile, ok := work.DockerStackSpec(decl.Metadata.Name, p.Service, raw)
		if err != nil || !ok || profile.Project != "demo" || profile.Service != p.Service {
			t.Fatal("profile could not be reconstructed")
		}
		if p.Service == "api" {
			if profile.CPUMillis != 250 || profile.MemoryBytes != 128<<20 || len(profile.Environment) != 1 ||
				profile.Environment[0].Key != "MODE" || (*svc.SecretDelivery)["API_TOKEN"] != "file" || svc.Probes.Readiness.HttpGet.Path != "/ready" {
				t.Fatal("missing public env, file binding, readiness or limits")
			}
			testStackDeploy(t, decl, pin)
		} else if svc.Availability != "stateful" || (*svc.Volumes)[0].ClaimRef.String() != dataClaim {
			t.Fatal("missing volume")
		}
	}
}

func testStackDeploy(t *testing.T, decl client.ApplicationDeclaration, pin string) {
	t.Helper()
	raw, err := json.Marshal(decl.Spec)
	if err != nil {
		t.Fatal(err)
	}
	app := `{"kind":"Application","metadata":` + dataMetadata("demo-api", formApp) + `,"spec":` + string(raw) + `}`
	for _, cmd := range []string{"compose submit " + formApp + " --registry-id " + formGroup, "compose deploy " + formApp} {
		api := formAPI{t: t, readResult: app}
		if exit, out := api.run(cmd); exit != 0 || !strings.Contains(string(api.body), pin) || strings.Contains(string(api.body), dataPassword) {
			t.Fatalf("stored digest submission failed: %d %s", exit, out)
		}
	}
	api := formAPI{t: t, readResult: strings.Replace(app, "demo-api", "other-api", 1)}
	if exit, _ := api.run("compose deploy " + formApp); exit == 0 || api.body != nil {
		t.Fatal("deployed an unrelated application")
	}
}

func TestComposeMissingPinsAndConflictingClaimsCannotApply(t *testing.T) {
	pin := "sha256:" + strings.Repeat("b", 64)
	source := `services:
  api:
    image: registry.example.test/app:v1
    expose: [8080]
    volumes: [disk:/a, cache:/b]
volumes:
  disk:
  cache:
`
	path := writeCompose(t, "compose.yaml", source)
	api := formAPI{t: t}
	base := []string{"compose", "apply", "sample", "--file", path, "--dry-run", "--group-id", formGroup, "--server-id", formTarget}
	for _, flags := range [][]string{
		{},
		{"--digest", "api=" + pin, "--volume-claim", "disk=" + dataClaim, "--volume-claim", "cache=" + dataClaim},
		{"--digest", "api=" + pin, "--digest", "api=" + pin},
	} {
		if exit, _ := api.invoke(append(base, flags...)...); exit == 0 || api.body != nil || api.reads != 0 {
			t.Fatal("ambiguous deployment reached API")
		}
	}
}
