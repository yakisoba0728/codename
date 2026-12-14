//go:build unix

package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/client/bootstrap"
)

func TestOfflineDoctorAndSupportBundle(t *testing.T) {
	dir := t.TempDir()
	var out, stderr bytes.Buffer
	opts := bootstrap.Options{ConfigDir: dir, Stdout: &out, Stderr: &stderr, Version: "v0.1.0", Getenv: func(key string) string {
		if key == "CODENAME_TOKEN" {
			t.Fatal("offline report requested a credential")
		}
		return ""
	}}
	run := func(want int, args ...string) {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if code := bootstrap.Run(t.Context(), args, opts); code != want {
			t.Fatalf("exit %d, want %d: %s", code, want, stderr.String())
		}
	}
	missing := filepath.Join(dir, "missing-configuration")
	run(1, "doctor", "--config-root", missing, "--lang", "ko", "-o", "json")
	var report struct {
		Kind    string
		Failed  int
		Checks  []struct{ Status, NextAction string }
		Related struct{ ErrorCode string }
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Kind != "LocalDiagnostics" || report.Failed == 0 {
		t.Fatalf("missing diagnostic: %+v, %v", report, err)
	}
	for _, check := range report.Checks {
		if check.Status == "fail" && check.NextAction == "" {
			t.Fatal("failed check has no remedy")
		}
	}
	path := filepath.Join(dir, "support.json")
	args := []string{"support-bundle", "--config-root", missing, "--file", path, "--error-code", "E-RUN-002"}
	run(0, args...)
	body, err := os.ReadFile(path)
	if err != nil || bytes.Contains(body, []byte(dir)) || json.Unmarshal(body, &report) != nil || report.Kind != "SupportBundle" ||
		report.Failed == 0 || report.Related.ErrorCode != "E-RUN-002" {
		t.Fatalf("missing or unsafe support report: %v", err)
	}
	if stat, err := os.Stat(path); err != nil || stat.Mode().Perm() != 0600 {
		t.Fatalf("support file permissions: %v", err)
	}
	run(1, args...)
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, after) {
		t.Fatal("repeated export changed the original file")
	}
}
