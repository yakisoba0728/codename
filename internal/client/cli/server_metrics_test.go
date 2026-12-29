package cli_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestServerHistoryIsOptInOnShowOnly(t *testing.T) {
	const path = "/api/v1/organizations/" + formOrg + "/servers/" + formTarget
	for _, tc := range []struct{ flag, query string }{
		{"", ""},
		{"--include-metrics-history", "includeMetricsHistory=true"},
		{"--include-metrics-history=false", "includeMetricsHistory=false"},
	} {
		api := formAPI{t: t, readOverride: func(r *http.Request) string {
			if r.URL.Path != path || r.URL.RawQuery != tc.query {
				t.Fatalf("unexpected server query: %s?%s", r.URL.Path, r.URL.RawQuery)
			}
			if tc.flag == "--include-metrics-history" {
				return `{"kind":"Server","status":{"phase":"Lost","metricsHistory":{"windowEnd":"2026-01-01T00:00:00Z","points":[]}}}`
			}
			return `{"kind":"Server","status":{"phase":"Lost"}}`
		}}
		args := []string{"server", "show", formTarget, "--org-id", formOrg, "-o", "json"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		exit, out := api.invoke(args...)
		var detail client.Server
		if exit != 0 || api.reads != 1 || api.body != nil || json.Unmarshal([]byte(out), &detail) != nil || detail.Status == nil ||
			(detail.Status.MetricsHistory != nil) != (tc.flag == "--include-metrics-history") {
			t.Fatalf("unexpected detail output for %s, exit %d", tc.flag, exit)
		}
	}
	api := formAPI{t: t}
	if exit, _ := api.invoke("server", "list", "--include-metrics-history"); exit == 0 || api.reads != 0 || api.body != nil {
		t.Fatal("server list should not fetch history")
	}
}
