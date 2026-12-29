package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/client/cli/templatecatalog"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/managedpg"
)

var templateNow = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

const (
	templateURL        = "00000000-0000-4000-8000-000000000010"
	templateKey        = "00000000-0000-4000-8000-000000000011"
	templateKeyVersion = "00000000-0000-4000-8000-000000000012"
)

func exampleArgs(t *testing.T, action, name string) []string {
	t.Helper()
	c, err := templatecatalog.Read(templateNow)
	if err != nil {
		t.Fatal(err)
	}
	item, err := c.Lookup(name)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"template", action, "main", "--template", name, "--template-version", item.Version, "--template-digest", item.Digest,
		"--accept-development", "--server-id", formTarget, "--group-id", formGroup, "-o", "json"}
	switch name {
	case templatecatalog.PostgreSQL:
		return append(args, "--volume-claim-id", dataClaim, "--password-secret-id", dataPassword)
	case templatecatalog.UptimeKuma:
		return append(args, "--volume-claim-id", dataClaim)
	case templatecatalog.Umami:
		return append(args, "--database-url-secret-id", templateURL, "--app-secret-id", templateKey)
	default:
		t.Fatal(name)
		return nil
	}
}

func offlineTemplate(t *testing.T, now time.Time, args ...string) (int, string, string) {
	t.Helper()
	var out, notes bytes.Buffer
	exit := cli.Run(t.Context(), args, cli.Options{Stdout: &out, Stderr: &notes,
		Getenv: func(string) string { return "" }, Now: func() time.Time { return now },
		NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
			t.Fatal("offline command opened an API client")
			return nil, nil
		}})
	return exit, out.String(), notes.String()
}

func TestTemplateDeploymentGuidance(t *testing.T) {
	for _, tc := range []struct{ app, en, ko string }{
		{"umami", "private app network", "앱 내부망"},
		{"uptime-kuma", "Existing ownership", "기존 볼륨의 소유권"},
	} {
		for lang, want := range map[string]string{"en": tc.en, "ko": tc.ko} {
			exit, out, _ := offlineTemplate(t, templateNow, "template", "show", tc.app, "--lang", lang)
			if exit != 0 || !strings.Contains(out, want) {
				t.Fatalf("missing %s deployment guidance for %s", lang, tc.app)
			}
		}
	}
}

func TestTemplateListShowHelpAndExpiry(t *testing.T) {
	exit, out, notes := offlineTemplate(t, templateNow, "template", "list", "-o", "json")
	var catalog templatecatalog.Catalog
	if exit != 0 || json.Unmarshal([]byte(out), &catalog) != nil || catalog.Official || catalog.Source != templatecatalog.Source || len(catalog.Templates) != 3 {
		t.Fatalf("unexpected catalog %d %s %s", exit, out, notes)
	}
	for _, item := range catalog.Templates {
		exit, out, _ := offlineTemplate(t, templateNow, "template", "show", item.Name, "-o", "json")
		var selected templatecatalog.Catalog
		if exit != 0 || json.Unmarshal([]byte(out), &selected) != nil || len(selected.Templates) != 1 || selected.Templates[0].Digest != item.Digest || !strings.Contains(out, item.PlatformDigest) {
			t.Fatal("show lacks the selected manifest or platform pin")
		}
	}
	for _, tc := range []struct{ lang, word string }{{"en", "development"}, {"ko", "개발용"}} {
		for _, args := range [][]string{{"template", "--help"}, {"template", "render", "--help"}, {"template", "apply", "--help"}, {"template", "show", "umami"}} {
			exit, out, notes := offlineTemplate(t, templateNow, append(args, "--lang", tc.lang)...)
			if exit != 0 || !strings.Contains(strings.ToLower(out+notes), tc.word) {
				t.Fatalf("missing %s preview boundary in %v %s %s", tc.lang, args, out, notes)
			}
		}
	}
	if exit, _, _ := offlineTemplate(t, catalog.ExpiresAt, "template", "list"); exit == 0 {
		t.Fatal("listed expired pins")
	}
	if exit, _, _ := offlineTemplate(t, catalog.ExpiresAt, exampleArgs(t, "render", "umami")...); exit == 0 {
		t.Fatal("rendered after catalog expiry")
	}
}

func TestTemplateRenderProducesOnlyOrdinaryCreationDocuments(t *testing.T) {
	for _, name := range []string{templatecatalog.PostgreSQL, templatecatalog.Umami, templatecatalog.UptimeKuma} {
		t.Run(name, func(t *testing.T) {
			args := exampleArgs(t, "render", name)
			exit, out, notes := offlineTemplate(t, templateNow, args...)
			if exit != 0 {
				t.Fatalf("cannot render %d %s %s", exit, out, notes)
			}
			declaration := checkTemplateSpec(t, []byte(out))
			checkTemplateService(t, name, declaration)
			checkPublishedTemplate(t, name, out)
			path := filepath.Join(t.TempDir(), "spec.json")
			args[1] = "preview"
			args = append(args, "--spec-file", path)
			exit, summary, _ := offlineTemplate(t, templateNow, args...)
			if exit != 0 || !strings.Contains(summary, `"referencesChecked":false`) || strings.Contains(summary, dataPassword) {
				t.Fatalf("unexpected export %d %s", exit, summary)
			}
			if exit, _, _ := offlineTemplate(t, templateNow, args...); exit == 0 {
				t.Fatal("overwrote an existing specification")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != out {
				t.Fatal("preview and file differ or file changed")
			}
		})
	}
}

// The control plane's TestExampleDocuments also runs these exact documents
// through its schema validators and the authorization boundary.
func checkPublishedTemplate(t *testing.T, name, rendered string) {
	t.Helper()
	path := filepath.Join("..", "..", "..", "docs", "examples", "template-"+name+".json")
	data, err := os.ReadFile(path)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, data) != nil || compact.String() != strings.TrimSpace(rendered) {
		t.Fatalf("published %s preview diverged from the CLI", name)
	}
}

func checkTemplateSpec(t *testing.T, data []byte) client.ApplicationDeclaration {
	t.Helper()
	var plan client.SpecPlan
	if json.Unmarshal(data, &plan) != nil || len(plan.Documents) != 1 || len(plan.BaseGenerations) != 1 {
		t.Fatalf("invalid declaration: %s", data)
	}
	gen, found := plan.BaseGenerations["Application/main"]
	decl, err := plan.Documents[0].AsApplicationDeclaration()
	if err != nil || !found || gen != 0 || decl.Metadata.Name != "main" || decl.Kind != "Application" || len(decl.Spec.Services) != 1 || len(decl.Spec.Placements) != 1 {
		t.Fatal("not a single create-only application")
	}
	for _, forbidden := range []string{"Route", "hostPort", "labels", "docker.sock", "entrypoint", "templateDigest", "publicKey", "signature", dataVersion} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Fatalf("unexpected field %s", forbidden)
		}
	}
	p := decl.Spec.Placements[0]
	if p.Replicas != 1 || p.GroupRef.String() != formGroup || p.Scheduling == nil || p.Scheduling.ServerRef == nil || p.Scheduling.ServerRef.String() != formTarget {
		t.Fatal("placement is not pinned to the reviewed server")
	}
	return decl
}

func checkTemplateService(t *testing.T, name string, decl client.ApplicationDeclaration) {
	t.Helper()
	c, _ := templatecatalog.Read(templateNow)
	item, _ := c.Lookup(name)
	svc, ok := decl.Spec.Services[name]
	if !ok || decl.Spec.Source == nil || decl.Spec.Source.Image == nil || *decl.Spec.Source.Image != item.Image {
		t.Fatal("image mismatch")
	}
	if name == templatecatalog.PostgreSQL {
		raw, err := json.Marshal(decl.Spec)
		_, known := managedpg.Inspect("main", raw)
		if err != nil || !known || !bytes.Contains(raw, []byte(dataClaim)) || !bytes.Contains(raw, []byte(dataPassword)) {
			t.Fatal("database lost its runtime profile")
		}
		return
	}
	if svc.Type != "web" || svc.Image == nil || *svc.Image != item.Image || svc.Ports == nil || len(*svc.Ports) != 1 || (*svc.Ports)[0].Port != item.Port ||
		svc.Probes == nil || svc.Probes.Readiness == nil || svc.Probes.Readiness.HttpGet == nil || svc.Probes.Readiness.HttpGet.Path != item.ReadinessPath {
		t.Fatal("incorrect private service or readiness probe")
	}
	if name == templatecatalog.UptimeKuma {
		if svc.Availability != "stateful" || svc.Volumes == nil || len(*svc.Volumes) != 1 || (*svc.Volumes)[0].ClaimRef.String() != dataClaim ||
			(*svc.Volumes)[0].MountPath != "/app/data" || svc.Env != nil {
			t.Fatal("incorrect Kuma writer")
		}
		return
	}
	if svc.Volumes != nil || svc.Env == nil || len(*svc.Env) != 2 || svc.SecretDelivery == nil {
		t.Fatal("missing Umami secret references")
	}
	for key, id := range map[string]string{"APP_SECRET": templateKey, "DATABASE_URL": templateURL} {
		v := (*svc.Env)[key]
		ref, err := v.AsEnvSecretRef()
		if err != nil || ref.SecretRef.String() != id || (*svc.SecretDelivery)[key] != "compat" {
			t.Fatal("incorrect Umami secret delivery")
		}
	}
}

func TestTemplateRejectsMissingPinsAndUnexpectedInputsBeforeWriting(t *testing.T) {
	base := exampleArgs(t, "render", "umami")
	path := filepath.Join(t.TempDir(), "never-created.json")
	change := func(flag, value string) []string {
		args := slices.Clone(base)
		args[slices.Index(args, flag)+1] = value
		return args
	}
	for _, args := range [][]string{
		change("--template", "../other"), change("--template-version", "latest"), change("--template-digest", "sha256:"+strings.Repeat("f", 64)),
		change("--app-secret-id", templateURL), change("--database-url-secret-id", "private-canary"), change("--server-id", ""),
		append(slices.Clone(base), "--volume-claim-id", dataClaim), append(slices.Clone(base), "--image", "image.example/app:latest"),
		append(slices.Clone(base), "--template", "postgresql"), append(slices.Clone(base), "--hook", "private-canary"),
		append(slices.Clone(base), "--accept-development=false"), append(slices.Clone(base), "--password", "private-canary"),
	} {
		exit, out, notes := offlineTemplate(t, templateNow, append(args, "--spec-file", path)...)
		if exit == 0 || strings.Contains(out+notes, "private-canary") {
			t.Fatal("unsafe input accepted or echoed")
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("partial specification left behind")
	}
}
