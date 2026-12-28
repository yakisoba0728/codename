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
		koNone       bool
	}{
		{"current observation",
			`{"phase":"Reconciled","observedGeneration":3,"routeGeneration":3,"tlsTermination":"edge","lastProbeAt":"2026-12-22T01:02:03Z","certificateExpiresAt":"2027-01-01T00:00:00Z"}`,
			[]string{"2027-01-01T00:00:00Z", "2026-12-22T01:02:03Z", "Codename edge", "edge"}, []string{"not observed"}, false},
		{"no observation",
			`{"phase":"Reconciled","observedGeneration":3,"routeGeneration":3,"tlsTermination":"edge"}`,
			[]string{"Certificate expires  not observed", "Last probe           not observed"}, nil, true},
		{"earlier generation",
			`{"phase":"Progressing","observedGeneration":2,"routeGeneration":3,"tlsTermination":"edge","lastProbeAt":"2026-12-22T01:02:03Z","certificateExpiresAt":"2027-01-01T00:00:00Z"}`,
			// An earlier generation's observation must not read as current.
			[]string{"not observed"}, []string{"2027-01-01", "2026-12-22"}, true},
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
			checkRouteTable(t, got.out, tc.want, tc.absent)
			ko := invoke(t, options, "route", "show", "--route-id", routeID, "--lang", "ko")
			requireStatus(t, ko, 0)
			if tc.koNone && !strings.Contains(ko.out, "관측 없음") {
				t.Errorf("Korean table lacks 관측 없음: %q", ko.out)
			}
		})
	}
}

// checkRouteTable requires every want line in the output and no absent text in the summary block above the raw fields.
func checkRouteTable(t *testing.T, out string, want, absent []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
	summary, _, _ := strings.Cut(out, "\n\n")
	for _, a := range absent {
		if strings.Contains(summary, a) {
			t.Errorf("unexpected %q in %q", a, summary)
		}
	}
}
