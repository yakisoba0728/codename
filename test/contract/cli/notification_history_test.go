package cli_test

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNotificationTestBuildsOnlyAnApprovedOneShotPlan(t *testing.T) {
	const path = "/api/v1/organizations/" + orgID + "/notifications/" + appID + "/test/plan"
	const body = `{"baseGeneration":3}`
	var calls atomic.Int32
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.URL.Path != path || !jsonEqual(string(data), body) || r.Header.Get("Idempotency-Key") == "" {
			t.Errorf("unexpected request %s %s body=%s err=%v", r.Method, r.URL.Path, data, err)
		}
		respond(w, 201, `{"metadata":{"uid":"`+requestID+`"},"status":{"risk":"sensitive"}}`)
	}, map[string]string{"CODENAME_ORG": orgID})
	run := func(args ...string) result {
		return invoke(t, options, append([]string{"notification", "test", appID, "--dry-run", "-o", "json"}, args...)...)
	}
	requireStatus(t, run("--base-generation", "0"), 2)
	requireStatus(t, run("--base-generation", "3", "--from-stdin"), 2)
	requireStatus(t, run("--base-generation", "3", "--request-file", "ignored"), 2)
	requireStatus(t, run("--base-generation", "3"), 0)
	options.Stdin = strings.NewReader(body)
	requireStatus(t, run("--from-stdin"), 0)
	if calls.Load() != 2 {
		t.Fatalf("expected two plan calls, got %d", calls.Load())
	}
}

func TestNotificationHistoryShowsSafeReasonAndRetryAt(t *testing.T) {
	const path = "/api/v1/organizations/" + orgID + "/notifications"
	const summary = `"uid":"` + appID + `","name":"alerts","eventTypes":["example.codename.deployment.failed"],"enabled":true,"generation":3,"lastDeliveryAt":"2026-12-21T10:02:00Z","lastDeliveryStatus":"failed"`
	const channel = `{` + summary + `,"recentDeliveries":[` +
		`{"eventId":"` + requestID + `","eventType":"example.codename.deployment.failed","attempt":2,"attemptedAt":"2026-12-21T10:02:00Z","status":"failed","failureCode":"http-503","nextRetryAt":"2026-12-21T10:03:00Z"},` +
		`{"eventId":"` + requestID + `","eventType":"example.codename.deployment.failed","attempt":1,"attemptedAt":"2026-12-21T10:01:50Z","status":"failed","failureCode":"timeout"}]}`
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("reading notification status initiated a delivery")
		}
		switch r.URL.Path {
		case path:
			respond(w, 200, `{"items":[{`+summary+`}]}`)
		case path + "/" + appID:
			respond(w, 200, channel)
		case path + "/" + requestID:
			respond(w, 200, `{`+summary+`}`)
		default:
			t.Errorf("unexpected route: %s", r.URL.Path)
		}
	}, map[string]string{"CODENAME_ORG": orgID})
	list := invoke(t, options, "notification", "list", "--lang", "en")
	requireStatus(t, list, 0)
	if !strings.Contains(strings.Join(strings.Fields(list.out), " "), "alerts "+appID+" failed") {
		t.Fatalf("unusable channel list: %s", list.out)
	}
	english := invoke(t, options, "notification", "show", appID, "--lang", "en")
	requireStatus(t, english, 0)
	table := strings.Join(strings.Fields(english.out), " ")
	for _, value := range []string{"FAILURE CODE NEXT RETRY AT", "2 failed http-503 2026-12-21T10:03:00Z " + requestID, "1 failed timeout - " + requestID} {
		if !strings.Contains(table, value) {
			t.Fatalf("missing %q in %s", value, table)
		}
	}
	ko := invoke(t, options, "notification", "show", appID, "--lang", "ko")
	requireStatus(t, ko, 0)
	if !strings.Contains(ko.out, "실패 코드") || !strings.Contains(ko.out, "다음 재시도 시각") {
		t.Fatalf("missing localized headings: %s", ko.out)
	}
	raw := invoke(t, options, "notification", "show", appID, "-o", "json")
	requireStatus(t, raw, 0)
	if !jsonEqual(raw.out, channel) {
		t.Fatalf("structured channel changed: %s", raw.out)
	}
	legacy := invoke(t, options, "notification", "show", requestID, "--lang", "en")
	requireStatus(t, legacy, 0)
	if strings.Contains(legacy.out, "NEXT RETRY") || !strings.Contains(legacy.out, "lastDeliveryStatus") {
		t.Fatalf("unobserved history: %s", legacy.out)
	}
}
