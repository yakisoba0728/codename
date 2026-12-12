package cli_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFollowResumesAfterLimitAndDeadline(t *testing.T) {
	var calls atomic.Int32
	env := map[string]string{"CODENAME_ORG": orgID, "CODENAME_PROJECT": projectID, "CODENAME_ENVIRONMENT": envID}
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		q := r.URL.Query()
		if n > 3 || q.Get("cursor") != fmt.Sprintf("c%d", n-1) || q.Get("follow") != "true" ||
			q.Get("limit") != "1" || q.Get("service") != "web" || q.Has("from") {
			t.Errorf("unexpected log page %d: %s", n, r.URL)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		if n == 3 {
			_, _ = fmt.Fprintln(w, `{"kind":"end","at":"2026-12-03T00:00:03Z","reason":"revoked"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"kind":"log","cursor":"c%d","at":"2026-12-03T00:00:01Z"}`+"\n", n)
		_, _ = fmt.Fprintf(w, `{"kind":"end","cursor":"c%d","at":"2026-12-03T00:00:02Z","reason":"%s"}`+"\n",
			n, []string{"limit", "deadline"}[n-1])
	}, env)
	got := invoke(t, options, "logs", appID, "--cursor", "c0", "--service", "web", "--follow", "--limit", "1", "-o", "ndjson")
	requireStatus(t, got, 3)
	if calls.Load() != 3 || strings.Count(got.out, "c1") != 1 || strings.Count(got.out, "c2") != 1 ||
		strings.Count(got.out, `"kind":"end"`) != 1 || !strings.Contains(got.errout, "E-STREAM-002") {
		t.Fatalf("follow requests=%d result=%+v", calls.Load(), got)
	}
}

func TestWaitConfirmsHeldBeforeStreamCloses(t *testing.T) {
	for _, phase := range []string{"Held", "Succeeded"} {
		t.Run(phase, func(t *testing.T) {
			var gets atomic.Int32
			opts := optionsFor(t, heldStreamHandler(t, phase, &gets), map[string]string{})
			got := invoke(t, opts, "operation", "wait", appID, "--timeout", "2s", "-o", "json")
			if gets.Load() != 1 || strings.Contains(got.out, "progress") {
				t.Fatalf("get count=%d result=%+v", gets.Load(), got)
			}
			if phase == "Succeeded" {
				requireStatus(t, got, 0)
				if !jsonEqual(got.out, operationJSON(phase)) {
					t.Fatalf("terminal operation=%+v", got)
				}
			} else {
				requireStatus(t, got, 8)
				if !strings.Contains(got.out, "E-WORK-002") {
					t.Fatalf("held result=%+v", got)
				}
			}
		})
	}
}

func heldStreamHandler(t *testing.T, phase string, gets *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case operationPath + "/stream":
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = fmt.Fprintln(w, `{"kind":"progress","cursor":"c1","at":"2026-12-03T00:00:00Z","phase":"Held","operationRef":"`+appID+`"}`)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
				return
			}
			<-r.Context().Done()
		case operationPath:
			gets.Add(1)
			respond(w, 200, operationJSON(phase))
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}
}
