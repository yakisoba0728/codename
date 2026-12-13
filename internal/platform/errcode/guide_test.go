package errcode

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestProblemGuideMatchesRegistry(t *testing.T) {
	guide, err := os.ReadFile("../../../docs/problems.md")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[Code]bool)
	for _, line := range strings.Split(string(guide), "\n") {
		if !strings.HasPrefix(line, "| `E-") {
			continue
		}
		fields := strings.Split(line, "|")
		if len(fields) != 8 {
			t.Fatalf("unexpected error table row: %s", line)
		}
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		code := Code(strings.Trim(fields[1], "`"))
		entry, ok := Lookup(code)
		if !ok || seen[code] {
			t.Fatalf("unknown or repeated code %s", code)
		}
		seen[code] = true
		checkGuideEntry(t, code, entry, fields)
	}
	for code := range registry {
		if !seen[code] {
			t.Errorf("missing %s in problems.md", code)
		}
	}
}

func checkGuideEntry(t *testing.T, code Code, entry Entry, fields []string) {
	t.Helper()
	status := strconv.Itoa(entry.HTTPStatus)
	if status == "0" {
		status = "—"
	}
	retry := "아니요"
	if entry.Retryable {
		retry = "예"
	}
	if fields[2] != status || fields[3] != strconv.Itoa(entry.CLIExit) || fields[4] == "" || fields[5] == "" || fields[6] != retry {
		t.Errorf("%s has stale status, exit code, guidance or retry policy", code)
	}
}
