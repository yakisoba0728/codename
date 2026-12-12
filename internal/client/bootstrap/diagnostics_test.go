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
