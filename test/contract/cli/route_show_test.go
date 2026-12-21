package cli_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestRouteShowTableReportsObservedCertificateOrNone checks the route table (E2E-04 ruling R-5): termination,
// certificate owner, expiry and last probe are shown for a current observation, and read "관측 없음"/"not observed"
// when nothing was observed or the observation belongs to an earlier route generation.
func TestRouteShowTableReportsObservedCertificateOrNone(t *testing.T) {
	const routeID = "00000000-0000-4000-8000-000000000006"
	const path = "/api/v1/organizations/" + orgID + "/projects/" + projectID + "/environments/" + envID + "/routes/" + routeID
	env := map[string]string{"CODENAME_ORG": orgID, "CODENAME_PROJECT": projectID, "CODENAME_ENVIRONMENT": envID, "CODENAME_TOKEN": canary}
	for _, tc := range []struct {
		name, status string
		want, absent []string
	}{
		{"current observation",
			`{"phase":"Reconciled","observedGeneration":3,"routeGeneration":3,"tlsTermination":"edge","lastProbeAt":"2026-12-22T01:02:03Z","certificateExpiresAt":"2027-01-01T00:00:00Z"}`,
			[]string{"2027-01-01T00:00:00Z", "2026-12-22T01:02:03Z", "Codename edge", "edge"}, []string{"not observed"}},
		{"no observation",
			`{"phase":"Reconciled","observedGeneration":3,"routeGeneration":3,"tlsTermination":"edge"}`,
			[]string{"Certificate expires  not observed", "Last probe           not observed"}, nil},
		{"earlier generation",
			`{"phase":"Progressing","observedGeneration":2,"routeGeneration":3,"tlsTermination":"edge","lastProbeAt":"2026-12-22T01:02:03Z","certificateExpiresAt":"2027-01-01T00:00:00Z"}`,
			[]string{"not observed"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != path {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				respond(w, 200, `{"apiVersion":"codename.example/v1alpha1","kind":"Route","metadata":{"uid":"`+routeID+`","name":"web","generation":3},"spec":{},"status":`+tc.status+`}`)
			}, env)
			got := invoke(t, options, "route", "show", "--route-id", routeID, "--lang", "en")
			requireStatus(t, got, 0)
			for _, want := range tc.want {
				if !strings.Contains(got.out, want) {
					t.Errorf("missing %q in %q", want, got.out)
				}
			}
			summary, _, _ := strings.Cut(got.out, "\n\n")
			for _, absent := range tc.absent {
				if strings.Contains(summary, absent) {
					t.Errorf("unexpected %q in %q", absent, summary)
				}
			}
			if tc.name == "earlier generation" && (strings.Contains(summary, "2027-01-01") || strings.Contains(summary, "2026-12-22")) {
				t.Errorf("an earlier generation's observation read as current: %q", summary)
			}
			ko := invoke(t, options, "route", "show", "--route-id", routeID, "--lang", "ko")
			requireStatus(t, ko, 0)
			if tc.name != "current observation" && !strings.Contains(ko.out, "관측 없음") {
				t.Errorf("Korean table lacks 관측 없음: %q", ko.out)
			}
		})
	}
}
