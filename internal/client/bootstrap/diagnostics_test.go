//go:build unix

package bootstrap

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func localDiagnostic(t *testing.T, dir string, env map[string]string, want int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	o := Options{ConfigDir: dir, Stdout: &stdout, Stderr: &stderr, Version: "v0.1.0-alpha.1",
		Getenv: func(key string) string {
			if key == tokenEnv {
				t.Fatal("local diagnostics requested a credential")
			}
			return env[key]
		}}
	exit := run(t.Context(), args, o, credentialStore{})
	if exit != want {
		t.Fatalf("exit %d, want %d, stdout %s, stderr %s", exit, want, stdout.String(), stderr.String())
	}
	for _, raw := range []string{canary, dir, "hidden.example", "private-team"} {
		if strings.Contains(stdout.String(), raw) || strings.Contains(stderr.String(), raw) {
			t.Fatal("diagnostic exposed an input value")
		}
	}
	return stdout.String()
}

func diagnosticFrom(t *testing.T, raw string) diagnosticReport {
	t.Helper()
	var report diagnosticReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		t.Fatal(err)
	}
	for _, c := range report.Checks {
		if c.Status == "fail" && c.Action == "" {
			t.Fatalf("no next action for %s", c.ID)
		}
	}
	return report
}

func diagnosticByID(t *testing.T, r diagnosticReport, id string) diagnosticCheck {
	t.Helper()
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("missing %s", id)
	return diagnosticCheck{}
}

func TestDoctorReportsLocalConfigurationWithoutConnecting(t *testing.T) {
	dir := configDirectory(t)
	const saved = `{"active":"private-team","contexts":{"private-team":{"server":"https://hidden.example","credentialRef":"private-team"}}}`
	putFile(t, dir, contextsName, saved, 0600)
	env := map[string]string{"CODENAME_OUTPUT": "json"}
	r := diagnosticFrom(t, localDiagnostic(t, dir, env, 0, "doctor"))
	if r.Kind != "LocalDiagnostics" || r.Version != "v0.1.0-alpha.1" || r.Failed != 0 ||
		diagnosticByID(t, r, "management.origin").Status != "pass" || diagnosticByID(t, r, "recovery.kitMetadata").Status != "skipped" {
		t.Fatalf("unexpected report: %+v", r)
	}
	env["CODENAME_SERVER"] = "https://other.example"
	r = diagnosticFrom(t, localDiagnostic(t, dir, env, 1, "doctor"))
	if diagnosticByID(t, r, "management.origin").Status != "fail" {
		t.Fatal("mismatched origin was accepted")
	}
	env["CODENAME_SERVER"] = "https://hidden.example"
	env["CODENAME_CA_FILE"] = putFile(t, dir, "ca.pem", canary, 0600)
	r = diagnosticFrom(t, localDiagnostic(t, dir, env, 1, "doctor"))
	if diagnosticByID(t, r, "management.ca").Status != "fail" {
		t.Fatal("invalid PEM was accepted")
	}
	putFile(t, dir, contextsName, canary, 0600)
	if out := localDiagnostic(t, dir, env, 1, "doctor", "--lang", "ko", "-o", "table"); !strings.Contains(out, "contexts.json 권한") {
		t.Fatalf("missing Korean remediation: %s", out)
	}
}

func TestDiagnosticsSkipBlockedManagementChecks(t *testing.T) {
	dir := configDirectory(t)
	env := map[string]string{"CODENAME_CA_FILE": filepath.Join(dir, canary)}
	r := diagnosticFrom(t, localDiagnostic(t, dir, env, 1, "doctor", "-o", "json"))
	if c := diagnosticByID(t, r, "management.origin"); r.Failed != 1 || c.Status != "fail" || !strings.Contains(c.Action, "CODENAME_SERVER") {
		t.Fatalf("missing origin for CA: %+v", r)
	}
	if c := diagnosticByID(t, r, "management.ca"); c.Status != "skipped" || c.Action != "" {
		t.Fatalf("reported a CA check without an origin: %+v", c)
	}

	const saved = `{"active":"private-team","contexts":{"private-team":{"server":"https://hidden.example"}}}`
	putFile(t, dir, contextsName, saved, 0600)
	env["CODENAME_SERVER"] = "https://other.example"
	r = diagnosticFrom(t, localDiagnostic(t, dir, env, 0, "support-bundle"))
	if r.Failed != 1 || diagnosticByID(t, r, "management.origin").Status != "fail" || diagnosticByID(t, r, "management.ca").Status != "skipped" {
		t.Fatalf("origin conflict counted as a CA failure: %+v", r)
	}

	env["CODENAME_SERVER"] = "https://hidden.example"
	env["CODENAME_ORG"] = canary
	r = diagnosticFrom(t, localDiagnostic(t, dir, env, 1, "doctor", "-o", "json"))
	if r.Failed != 1 || !strings.Contains(diagnosticByID(t, r, "management.origin").Action, "CODENAME_ORG") ||
		diagnosticByID(t, r, "management.ca").Status != "skipped" {
		t.Fatalf("expected organization remediation: %+v", r)
	}

	env["CODENAME_CONTEXT"] = canary
	r = diagnosticFrom(t, localDiagnostic(t, dir, env, 1, "doctor", "-o", "json", "--config-root", filepath.Join(dir, "missing")))
	if r.Failed != 2 || diagnosticByID(t, r, "context").Status != "fail" ||
		diagnosticByID(t, r, "management.origin").Status != "skipped" || diagnosticByID(t, r, "management.ca").Status != "skipped" ||
		!strings.Contains(diagnosticByID(t, r, "installation.roles").Action, "--config-root") {
		t.Fatalf("expected only independent failures: %+v", r)
	}
}

func TestDoctorExplainsCAFailure(t *testing.T) {
	dir := configDirectory(t)
	const saved = `{"active":"private-team","contexts":{"private-team":{"server":"https://hidden.example"}}}`
	putFile(t, dir, contextsName, saved, 0600)
	path := filepath.Join(dir, "ca.pem")
	env := map[string]string{"CODENAME_CA_FILE": path}
	check := func(want string) {
		t.Helper()
		r := diagnosticFrom(t, localDiagnostic(t, dir, env, 1, "doctor", "--lang", "ko", "-o", "json"))
		c := diagnosticByID(t, r, "management.ca")
		if r.Failed != 1 || c.Status != "fail" || !strings.Contains(c.Action, want) {
			t.Fatalf("expected %q in CA action: %+v", want, r)
		}
	}
	check("CODENAME_SERVER")
	env["CODENAME_SERVER"] = "https://hidden.example"
	check("경로")
	putFile(t, dir, "ca.pem", canary, 0600)
	check("PEM")

	const withCA = `{"active":"private-team","contexts":{"private-team":{"server":"https://hidden.example","caFile":"ca.pem"}}}`
	putFile(t, dir, contextsName, withCA, 0600)
	delete(env, "CODENAME_SERVER")
	env["CODENAME_CA_FILE"] = filepath.Join(dir, "missing")
	check("PEM")
}

func TestDiagnosticsRoleConfigSizeLimit(t *testing.T) {
	dir := configDirectory(t)
	for _, role := range []string{"api", "gateway", "signer", "worker"} {
		if err := os.Mkdir(filepath.Join(dir, role), 0700); err != nil {
			t.Fatal(err)
		}
	}
	atLimit := strings.Repeat(" ", 64<<10)
	putFile(t, dir, "api/environment", atLimit+canary, 0400)
	putFile(t, dir, "gateway/server.json", atLimit, 0400)
	putFile(t, dir, "signer/server.json", canary, 0600)
	putFile(t, dir, "worker/server.json", atLimit+" ", 0600)
	r := diagnosticFrom(t, localDiagnostic(t, dir, nil, 0, "support-bundle", "--config-root", dir))
	if r.Failed != 1 || diagnosticByID(t, r, "installation.api").Status != "pass" ||
		diagnosticByID(t, r, "installation.gateway").Status != "pass" {
		t.Fatalf("unexpected role size checks: %+v", r)
	}
	if c := diagnosticByID(t, r, "installation.worker"); c.Status != "fail" || !strings.Contains(c.Action, "64 KiB") {
		t.Fatalf("missing role size limit: %+v", c)
	}
	out := localDiagnostic(t, dir, nil, 1, "doctor", "--lang", "ko", "--config-root", dir)
	if !strings.Contains(out, "installation.worker") || !strings.Contains(out, "64KiB") {
		t.Fatalf("missing Korean size remediation: %s", out)
	}
}

func TestDoctorDistinguishesRoleFileProblems(t *testing.T) {
	dir := configDirectory(t)
	for _, role := range []string{"api", "gateway", "signer"} {
		if err := os.Mkdir(filepath.Join(dir, role), 0700); err != nil {
			t.Fatal(err)
		}
	}
	putFile(t, dir, "api/environment", "", 0400)
	putFile(t, dir, "gateway/server.json", canary, 0644)
	if err := os.Symlink("../api/environment", filepath.Join(dir, "signer/server.json")); err != nil {
		t.Fatal(err)
	}
	r := diagnosticFrom(t, localDiagnostic(t, dir, nil, 1, "doctor", "--config-root", dir, "--lang", "ko", "-o", "json"))
	if r.Failed != 4 {
		t.Fatalf("expected four role failures: %+v", r)
	}
	for role, want := range map[string]string{"api": "비어", "gateway": "0400", "signer": "일반 파일", "worker": "누락"} {
		if c := diagnosticByID(t, r, "installation."+role); c.Status != "fail" || !strings.Contains(c.Action, want) {
			t.Errorf("missing %s remediation: %+v", role, c)
		}
	}
}

func TestSupportBundleOnlyExportsSelectedChecks(t *testing.T) {
	dir := configDirectory(t)
	for _, name := range []string{"api/environment", "worker/server.json", "gateway/server.json", "signer/server.json"} {
		if err := os.Mkdir(filepath.Join(dir, filepath.Dir(name)), 0700); err != nil {
			t.Fatal(err)
		}
		putFile(t, dir, name, canary, 0600)
	}
	kit := putFile(t, dir, "kit", canary, 0644)
	args := []string{"support-bundle", "--config-root", dir, "--recovery-kit-file", kit}
	raw := localDiagnostic(t, dir, nil, 0, args...)
	report := diagnosticFrom(t, raw)
	if report.Kind != "SupportBundle" || report.Failed != 1 || diagnosticByID(t, report, "recovery.kitMetadata").Status != "fail" {
		t.Fatalf("unexpected kit check: %+v", report)
	}
	for _, role := range []string{"api", "worker", "gateway", "signer"} {
		if diagnosticByID(t, report, "installation."+role).Status != "pass" {
			t.Fatalf("missing %s", role)
		}
	}
	output := filepath.Join(dir, "bundle.json")
	save := append(args, "--file", output)
	if localDiagnostic(t, dir, nil, 0, save...) != "" {
		t.Fatal("file export wrote stdout")
	}
	if info, err := os.Stat(output); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("bundle is not private")
	}
	localDiagnostic(t, dir, nil, 1, save...)
	if b, err := os.ReadFile(output); err != nil || string(b) != raw {
		t.Fatal("bundle changed or was overwritten")
	}
	if err := os.Chmod(filepath.Join(dir, "worker/server.json"), 0644); err != nil {
		t.Fatal(err)
	}
	r := diagnosticFrom(t, localDiagnostic(t, dir, nil, 1, "doctor", "--config-root", dir, "-o", "json"))
	if diagnosticByID(t, r, "installation.worker").Status != "fail" {
		t.Fatal("role mode ignored")
	}
}

func TestDoctorSpaceAndArguments(t *testing.T) {
	dir := configDirectory(t)
	space := diagnosticFrom(t, localDiagnostic(t, dir, nil, 1, "doctor", "--state-dir", dir, "--min-free-bytes", "18446744073709551615", "-o", "json"))
	if c := diagnosticByID(t, space, "storage"); c.Status != "fail" || runtime.GOOS == "linux" && c.Available == nil {
		t.Fatalf("bad disk check: %+v", c)
	}
	for _, args := range [][]string{
		{"doctor", "--config-root", "relative"}, {"doctor", "--min-free-bytes", "2"}, {"doctor", "--recovery-kit-file="},
		{"doctor", "--file", dir}, {"doctor", "-o", "html"}, {"support-bundle", "--file", "relative"}, {"support-bundle", "--upload", canary},
	} {
		if out := localDiagnostic(t, dir, nil, 2, args...); out != "" {
			t.Fatalf("invalid command wrote %s", out)
		}
	}
	for _, cmd := range []string{"doctor", "support-bundle"} {
		if out := localDiagnostic(t, dir, nil, 0, cmd, "--help"); !strings.Contains(out, "--state-dir") {
			t.Fatal("missing usage")
		}
	}
	if diagnosticVersion(canary) != "custom" || diagnosticVersion("") != "dev" {
		t.Fatal("unexpected build metadata")
	}
}

func TestSupportBundleExplicitReferences(t *testing.T) {
	dir := configDirectory(t)
	if plain := diagnosticFrom(t, localDiagnostic(t, dir, nil, 0, "support-bundle")); plain.Related != nil {
		t.Fatal("unexpected default references")
	}
	report := diagnosticFrom(t, localDiagnostic(t, dir, nil, 0, "support-bundle", "--operation-id", org, "--error-code", "E-RUN-002"))
	if report.Related == nil || *report.Related != (diagnosticReferences{Operation: org, Code: "E-RUN-002"}) {
		t.Fatal("missing explicit references")
	}
	for _, opt := range []string{"--operation-id", "--server-id", "--release-id", "--error-code"} {
		localDiagnostic(t, dir, nil, 2, "support-bundle", opt, canary)
	}
}
