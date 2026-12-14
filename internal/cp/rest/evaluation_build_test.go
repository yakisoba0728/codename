package rest

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

// An evaluation installation deploys prepared images only: a Git build plan is
// refused with E-RUN-002 before the release service is reached (E2E-29), while
// image plans and standard installations still plan.
func TestEvaluationRefusesGitBuildBeforePlanning(t *testing.T) {
	git := &server.DeployPlan{Git: &server.GitDeployInput{SourceSha: "0123456789abcdef0123456789abcdef01234567"}}
	image := &server.DeployPlan{Oci: &server.ArtifactDeployInput{}}
	for _, tc := range []struct {
		name, profile string
		body          *server.DeployPlan
		refused       bool
	}{
		{"evaluation git", "evaluation", git, true},
		{"evaluation image", "evaluation", image, false},
		{"standard git", "standard", git, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := strictServer{config: Config{IsolationProfile: tc.profile}}
			planned, err := planDeploy(t, s, tc.body)
			if tc.refused && (planned || !errors.Is(err, errcode.RUN002)) {
				t.Fatalf("Git build plan was not refused before planning: planned=%v err=%v", planned, err)
			}
			if !tc.refused && !planned {
				t.Fatalf("plan was refused before the release service: %v", err)
			}
		})
	}
}

// planDeploy reports whether the request got past the profile check. The
// server has no release service, so reaching it panics on the nil service.
func planDeploy(t *testing.T, s strictServer, body *server.DeployPlan) (planned bool, err error) {
	t.Helper()
	defer func() {
		if recover() != nil {
			planned = true
		}
	}()
	_, err = s.planAppDeploy(t.Context(), server.PlanAppDeployRequestObject{Body: body})
	return false, err
}
