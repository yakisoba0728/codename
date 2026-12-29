package bootstrap

import (
	"bytes"
	"errors"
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
