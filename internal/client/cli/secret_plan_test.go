package cli_test

import (
	"strings"
	"testing"
)

func TestSecretBindingPinsAppAndSecretSeparately(t *testing.T) {
	base := "secret bind " + formTarget + " --app-id " + formApp + " --version 2 --key DATABASE_URL"
	api := formAPI{t: t}
	if exit, out := api.run(base); exit != 0 || api.reads != 1 || !strings.Contains(api.postedPath, "/"+formTarget+"/") ||
		!strings.Contains(string(api.body), formApp) || strings.Contains(string(api.body), formTarget) {
		t.Fatalf("unexpected binding %s %s %s", api.postedPath, api.body, out)
	}
	wrong := formAPI{t: t, wrongScope: true}
	if exit, _ := wrong.run(base); exit == 0 || wrong.reads != 1 || wrong.body != nil {
		t.Fatal("submitted a binding across environments")
	}
	for _, command := range []string{
		base + " --version 0", base + " --delivery text", base + " --app-name other", base + " --base-generation 0",
		base + " --service 'bad'", base + " --key lower", base + " --from-stdin",
		base + " --idempotency-key abcdefghijklmnopqrstuvwxyz",
		"secret revoke " + formTarget + " --base-generation -2",
		"secret revoke " + formTarget + " --base-generation 2 --request-file missing",
	} {
		bad := formAPI{t: t}
		if exit, _ := bad.run(command); exit == 0 || bad.body != nil || bad.reads != 0 {
			t.Fatalf("bad request reached server: %s", command)
		}
	}
}

func TestSecretReviewCommandsAreBoundToTheResponse(t *testing.T) {
	data := `{"kind":"SecretRef","metadata":{"uid":"` + formTarget + `","org":"` + formOrg + `","generation":13},"spec":{"key":"DATABASE_URL"},"status":{"version":6,"needsReview":true,"phase":"Pending"}}`
	api := formAPI{t: t, readResult: `{"items":[` + data + `]}`}
	if exit, out := api.invoke("secret", "list", "--lang", "en"); exit != 0 || !strings.Contains(out, "DATABASE_URL") ||
		!strings.Contains(out, "REQUIRED") || !strings.Contains(out, formTarget) || !strings.Contains(out, "13") {
		t.Fatalf("missing review column: %s", out)
	}
	api.readResult = data
	command := "codename secret revoke " + formTarget + " --org-id " + formOrg + " --base-generation 13 --dry-run"
	if exit, out := api.invoke("secret", "show", formTarget); exit != 0 || !strings.Contains(out, command) || api.body != nil {
		t.Fatalf("missing review plan: %s", out)
	}
	if exit, out := api.invoke("secret", "show", formTarget, "-o", "json"); exit != 0 || strings.Contains(out, "codename secret revoke") {
		t.Fatalf("command leaked into JSON: %s", out)
	}
	for _, mismatched := range []string{
		strings.Replace(data, formTarget, formApp, 1), strings.Replace(data, formOrg, formEnv, 1),
		strings.Replace(data, "true", "false", 1), strings.Replace(data, "13", "0", 1),
	} {
		api.readResult = mismatched
		if exit, out := api.invoke("secret", "show", formTarget); exit != 0 || strings.Contains(out, "codename secret revoke") {
			t.Fatalf("unsafe review plan: %s", out)
		}
	}
}

func TestFlatRegistryListShowsItsID(t *testing.T) {
	api := formAPI{t: t, readResult: `{"items":[{"uid":"` + formTarget + `","name":"images","repository":"team/hello"}]}`}
	if exit, out := api.invoke("registry", "list"); exit != 0 || !strings.Contains(out, formTarget) || !strings.Contains(out, "images") {
		t.Fatalf("missing registry UID: %s", out)
	}
}
