package cli_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
)

const (
	streamAt      = `"at":"2026-12-03T00:00:00Z"`
	progressLine  = `{"kind":"progress",` + streamAt + `,"cursor":"p1","phase":"Queued","operationRef":"` + appID + `"}` + "\n"
	heartbeatLine = `{"kind":"heartbeat",` + streamAt + `}` + "\n"
	completeLine  = `{"kind":"end",` + streamAt + `,"reason":"complete"}` + "\n"
)

func TestWaitNDJSONDrainsPagesBeforeCheckingTerminalState(t *testing.T) {
	const gap = `{"kind":"gap",` + streamAt + `,"cursor":"g2","reason":"retention"}` + "\n"
	const finished = `{"kind":"progress",` + streamAt + `,"cursor":"p3","phase":"Succeeded","operationRef":"` + appID + `"}` + "\n"
	const from = "2026-12-02T00:00:00Z"
	pages := []struct{ cursor, body string }{
		{"start", progressLine + heartbeatLine + `{"kind":"end",` + streamAt + `,"cursor":"ignored","reason":"limit"}` + "\n"},
		{"p1", gap + `{"kind":"end",` + streamAt + `,"reason":"deadline"}` + "\n"},
		{"g2", finished + `{"kind":"end",` + streamAt + `,"cursor":"p3","reason":"limit"}` + "\n"},
		{"p3", completeLine},
	}
	var streams, gets atomic.Int32
	opts := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == operationPath {
			gets.Add(1)
			respond(w, 200, operationJSON("Succeeded"))
			return
		}
		index := int(streams.Add(1)) - 1
		q := r.URL.Query()
		if r.URL.Path != operationPath+"/stream" || index >= len(pages) || q.Get("cursor") != pages[index].cursor ||
			q.Get("from") != from || q.Get("includeLogs") != "true" || q.Get("limit") != "1" {
			t.Errorf("unexpected stream request %d: %s", index, r.URL)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, pages[index].body)
	}, map[string]string{})
	got := invoke(t, opts, "operation", "wait", appID, "--cursor", "start", "--include-logs", "--from", from, "--limit", "1", "-o", "ndjson")
	requireStatus(t, got, 0)
	if int(streams.Load()) != len(pages) || gets.Load() != 1 || got.errout != "" || got.out != progressLine+heartbeatLine+gap+finished+completeLine {
		t.Fatalf("streams=%d gets=%d result=%+v", streams.Load(), gets.Load(), got)
	}
}

func TestWaitNDJSONDoesNotMaskStreamErrorsWithSuccessfulOperation(t *testing.T) {
	const unavailable = `{"kind":"end",` + streamAt + `,"reason":"unavailable"}` + "\n"
	for _, tc := range []struct{ name, body, out, code string }{
		{"truncated", progressLine + strings.TrimSuffix(completeLine, "\n"), progressLine, "E-PLATFORM-002"},
		{"unavailable", unavailable, unavailable, "E-PLATFORM-002"},
		{"wrong operation", strings.Replace(progressLine, appID, projectID, 1) + completeLine, "", "E-PLATFORM-001"},
		{"unknown phase", strings.Replace(progressLine, "Queued", "Unknown", 1) + completeLine, "", "E-PLATFORM-001"},
		{"no progress", `{"kind":"end",` + streamAt + `,"reason":"limit","cursor":"unwritten"}` + "\n", "", "E-PLATFORM-002"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == operationPath {
					respond(w, 200, operationJSON("Succeeded"))
					return
				}
				w.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = io.WriteString(w, tc.body)
			}, map[string]string{})
			got := invoke(t, opts, "operation", "wait", appID, "--timeout", "2s", "-o", "ndjson")
			requireStatus(t, got, 9)
			if got.out != tc.out || !strings.Contains(got.errout, tc.code) || !strings.Contains(got.errout, appID) {
				t.Fatalf("stream failure: %+v", got)
			}
		})
	}
}

func TestFollowErrorsUseStderrBeforeFirstRecord(t *testing.T) {
	const expired = `{"code":"E-STREAM-001","status":410,"firstAvailableCursor":"first_valid","requestId":"` + requestID + `","detail":"remote detail"}`
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   []string
		exit   int
	}{
		{"expired cursor", 410, expired, []string{"E-STREAM-001", "first_valid", requestID}, 5},
		{"empty cursor problem", 410, "", []string{"E-STREAM-001"}, 5},
		{"embedded cursor problem", 200, `{"kind":"end",` + streamAt + `,"reason":"limit","problem":` + expired + `}`, []string{"E-STREAM-001", "first_valid", requestID}, 5},
		{"revoked", 200, `{"kind":"end",` + streamAt + `,"reason":"revoked","problem":{"requestId":"` + requestID + `","detail":"remote detail"}}`, []string{"E-STREAM-002", requestID}, 3},
		{"unknown problem", 200, `{"kind":"end",` + streamAt + `,"reason":"complete","problem":{"detail":"remote detail"}}`, []string{"E-PLATFORM-001"}, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"CODENAME_ORG": orgID, "CODENAME_PROJECT": projectID, "CODENAME_ENVIRONMENT": envID}
			opts := optionsFor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/problem+json")
				if tc.status == 200 {
					w.Header().Set("Content-Type", "application/x-ndjson")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprintln(w, tc.body)
			}, env)
			got := invoke(t, opts, "logs", appID, "--follow", "--cursor", "start", "-o", "json")
			requireStatus(t, got, tc.exit)
			if got.out != "" || strings.Contains(got.errout, "remote detail") {
				t.Fatalf("unexpected stream output: %+v", got)
			}
			for _, want := range tc.want {
				if !strings.Contains(got.errout, want) {
					t.Errorf("missing %q in %q", want, got.errout)
				}
			}
		})
	}
}

func waitProgressOptions(t *testing.T, body string) cli.Options {
	t.Helper()
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == operationPath {
			respond(w, 200, operationJSON("Succeeded"))
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, body)
	}, map[string]string{})
	base := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	// The clock advances 6 seconds per reading: the wait start, then each printed line.
	options.Now = func() time.Time { return base.Add(time.Duration(calls.Add(1)-1) * 6 * time.Second) }
	return options
}

func TestWaitTablePrintsProgressOnStderr(t *testing.T) {
	record := func(cursor, phase, step string) string {
		return `{"kind":"progress",` + streamAt + `,"cursor":"` + cursor + `","phase":"` + phase + `","operationRef":"` + appID + `"` + step + `}` + "\n"
	}
	const gap = `{"kind":"gap",` + streamAt + `,"cursor":"g1","reason":"retention"}` + "\n"
	body := record("p1", "Queued", "") + heartbeatLine + record("p2", "Queued", "") +
		record("p3", "Build", `,"step":2`) + gap + record("p4", "Build", `,"step":2`) + completeLine
	for _, tc := range []struct{ lang, want string }{
		{"en", "Waiting for operation " + appID + ". If interrupted, resume with: codename operation wait " + appID + "\n" +
			"00:06 Queued\n00:12 Build step 2\n00:18 Some progress records were skipped\n00:24 Build step 2\n"},
		{"ko", "작업 " + appID + " 완료를 기다리는 중입니다. 중단되면 다음으로 이어서 추적하세요: codename operation wait " + appID + "\n" +
			"00:06 Queued\n00:12 Build 단계 2\n00:18 일부 진행 기록을 건너뛰었습니다\n00:24 Build 단계 2\n"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			got := invoke(t, waitProgressOptions(t, body), "operation", "wait", appID, "--lang", tc.lang)
			quiet := invoke(t, waitProgressOptions(t, completeLine), "operation", "wait", appID, "--lang", tc.lang, "-o", "table")
			requireStatus(t, got, 0)
			requireStatus(t, quiet, 0)
			if got.errout != tc.want || got.out != quiet.out || got.out == "" {
				t.Errorf("stderr = %q, want %q (stdout %q vs %q)", got.errout, tc.want, got.out, quiet.out)
			}
		})
	}
}

func TestWaitJSONAndYAMLStayQuietOnStderr(t *testing.T) {
	body := progressLine + completeLine
	for _, format := range []string{"json", "yaml"} {
		got := invoke(t, waitProgressOptions(t, body), "operation", "wait", appID, "-o", format)
		requireStatus(t, got, 0)
		if got.errout != "" || got.out == "" {
			t.Errorf("%s output = %+v", format, got)
		}
	}
}
