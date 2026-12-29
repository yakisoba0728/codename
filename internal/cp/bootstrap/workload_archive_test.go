package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkloadArchiveOwnerCommandDoesNotOpenAControlPlaneRole(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := RunWithOutput(t.Context(), []string{"workload-archive", "--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "--credential-file") {
		t.Fatal("missing help")
	}
	for _, args := range [][]string{
		{"upload", "--secret-key", "never-print"},
		{"download", "--id", "../never-print", "--directory", "/data", "--credential-file", "/key", "--verification-key-file", "/public"},
		{"verify", "--max-bytes", "-1"}, {"delete"},
	} {
		stderr.Reset()
		if code := RunWithOutput(t.Context(), append([]string{"workload-archive"}, args...), &stdout, &stderr); code == 0 || strings.Contains(stderr.String(), "never-print") || stdout.Len() != 0 {
			t.Fatal("unsafe transfer request")
		}
	}
	if strings.Contains(workloadTransferFailure(errors.New("never-print")), "never-print") {
		t.Fatal("leaked transport error")
	}
}

func TestWorkloadArchivePipelineAcceptsOnlySingleSuccessfulCaptures(t *testing.T) {
	id := strings.Repeat("b", 64)
	args := []string{"upload", "--id", "-", "--directory", "/store", "--verification-key-file", "/keys/signing.pub", "--credential-file", "/config/destination"}
	for _, status := range []string{"created", "already-captured"} {
		body := `{"id":"` + id + `","status":"` + status + `","bytes":1889,"source":{}}`
		cmd, err := parseWorkloadArchive(args, strings.NewReader(body))
		if err != nil || cmd.ID != id || cmd.MaxBytes != 32<<30 {
			t.Fatal("cannot select captured archive")
		}
	}
	for _, body := range []string{"", `{"status":"created","id":"` + id + `"} {}`, `{"status":"created","status":"created","id":"` + id + `"}`,
		`{"status":"captured-writer-held","id":"` + id + `"}`, strings.Repeat(" ", 4097) + `{"id":"` + id + `","status":"created"}`} {
		if _, err := parseWorkloadArchive(args, strings.NewReader(body)); err == nil {
			t.Fatal("invalid capture selected")
		}
	}
	args[0] = "download"
	if _, err := parseWorkloadArchive(args, strings.NewReader("")); err == nil {
		t.Fatal("implicit download selection")
	}
}

func TestInspectWorkloadDestinationIsLocalAndPrivate(t *testing.T) {
	private := func() string {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	key := filepath.Join(private(), "signing.pub")
	credentials := filepath.Join(private(), "s3.json")
	if err := os.WriteFile(key, bytes.Repeat([]byte{1}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := `{"installation":"00000000-0000-4000-8000-000000000001","organization":"00000000-0000-4000-8000-000000000002",
		"endpoint":"https://storage.example.test","bucket":"backups","prefix":"team/daily","region":"us-east-1",
		"access_key_id":"fixture-access","secret_key":"fixture-private","session_token":"fixture-temporary"}`
	if err := os.WriteFile(credentials, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"workload-archive", "inspect", "--directory", private(), "--verification-key-file", key, "--credential-file", credentials}
	var stdout, stderr bytes.Buffer
	var result struct {
		DestinationDigest string `json:"destinationDigest"`
		Destination       struct {
			Prefix string `json:"prefix"`
		} `json:"destination"`
	}
	if code := RunWithOutput(t.Context(), args, &stdout, &stderr); code != 0 || stderr.Len() != 0 ||
		json.Unmarshal(stdout.Bytes(), &result) != nil || len(result.DestinationDigest) != 64 ||
		result.Destination.Prefix != "team/daily" || strings.Contains(stdout.String(), "fixture-") {
		t.Fatal("inspection failed or leaked credentials")
	}
	stdout.Reset()
	raw = strings.Replace(raw, "storage.example.test", "storage.example.test?key=fixture-query", 1)
	if err := os.WriteFile(credentials, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := RunWithOutput(t.Context(), args, &stdout, &stderr); code == 0 || stdout.Len() != 0 || strings.Contains(stderr.String(), "fixture-") {
		t.Fatal("invalid endpoint accepted or leaked in diagnostics")
	}
}
