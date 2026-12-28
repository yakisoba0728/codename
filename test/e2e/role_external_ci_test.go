//go:build linux && deploy && integration

package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
)

// The external publisher owns the signing key. The scoped CI token may submit
// the resulting digest, but the owner must independently approve deployment.
func testExternalCI(t *testing.T) {
	s := startFullStack(t, prepareDeployStack)
	r := prepareDeployTenant(t, s, "e2e/external-ci")
	// init only provisions private installations. Switch the disposable fixture
	// after onboarding and start the shipped public profile on lab loopback.
	_, err := s.admin.Exec(t.Context(), "UPDATE codename.installations SET access_profile='public' WHERE id=$1", s.installation)
	require(t, err)
	key := newRoleDeploy(t, s, r)
	var access server.AccessStatus
	decode(t, r.owner.get(t, "CI access profile", "/api/v1/access"), http.StatusOK, "access", &access)
	if access.AccessProfile != "public" || !access.AdminMfaConfigured || !access.LoginRateLimitEnabled {
		t.Fatal("the isolated API did not start with a ready public profile")
	}
	daemon := s.daemons()[0]
	r.connectRegistry(t, daemon)
	r.node = s.enrollNode(t, "ci-workload", daemon)
	r.declareApp(t, r.node)
	s.applyDeclaration(t, r.environment, "Application", "other-app", r.appSpec())
	other := s.namedUID(t, r.environment+"/applications", "other-app")
	var app server.Application
	decode(t, r.owner.get(t, "CI target", r.appPath()), http.StatusOK, "application", &app)
	meta := app.Metadata
	ci := s.ownerToken(map[string]any{
		"kind": "ci", "projectRef": meta.Project.String(), "environmentRef": meta.Environment.String(),
		"applicationRef": r.application, "scopes": []string{"artifacts:write", "operations:read"},
	})
	if !strings.HasPrefix(ci, "cdn_ci_") {
		t.Fatal("expected an application-scoped CI credential")
	}
	layout, digest := s.deployImageVariant(t, "ci-approved")
	r.publishImage(t, layout, digest, "workload", key)
	// Move the declared tag. Deployment must still resolve the submitted digest.
	layout, moved := s.deployImageVariant(t, "ci-newer")
	r.publishImage(t, layout, moved, "workload", key)
	if moved == digest {
		t.Fatal("the CI tag did not move")
	}
	input := server.ArtifactPlan{BaseGeneration: meta.Generation, RegistryRef: server.UID(r.registry),
		Digest: digest, SourceSha: new(r6Commit)}
	path := r.appPath() + "/artifacts/plan"
	post := func(path string, body any, headers map[string]string) apiReply {
		t.Helper()
		return s.api.call(t, http.MethodPost, path, ci, body, headers)
	}
	hidden(t, post(r.environment+"/applications/"+other.String()+"/artifacts/plan", input, idempotent()))
	wrong := input
	wrong.RegistryRef = server.UID(newWorkID(t))
	hidden(t, post(path, wrong, idempotent()))
	planKey := idempotent()
	planned := post(path, input, planKey)
	var plan, replay server.ChangePlan
	decode(t, planned, http.StatusCreated, "CI artifact plan", &plan)
	decode(t, post(path, input, planKey), http.StatusCreated, "replayed CI plan", &replay)
	if plan.Metadata.Uid != replay.Metadata.Uid || plan.Spec.SubjectRef.Uid != meta.Uid ||
		plan.Metadata.Project == nil || *plan.Metadata.Project != meta.Project ||
		plan.Metadata.Environment == nil || *plan.Metadata.Environment != meta.Environment {
		t.Fatal("the CI plan replay or its target changed")
	}
	wrong = input
	wrong.SourceSha = new(strings.Repeat("a", 40))
	refused(t, post(path, wrong, planKey), http.StatusConflict, "E-PLAN-004")
	applyPath := "/api/v1/change-plans/" + plan.Metadata.Uid.String() + "/apply"
	applyKey := idempotent()
	applyKey["If-Match"] = planned.etag
	var submit, duplicate, read server.Operation
	decode(t, post(applyPath, server.ApplyInput{}, applyKey), http.StatusAccepted, "CI submit", &submit)
	decode(t, post(applyPath, server.ApplyInput{}, applyKey), http.StatusAccepted, "replayed CI submit", &duplicate)
	decode(t, s.api.call(t, http.MethodGet, "/api/v1/operations/"+submit.Metadata.Uid.String(), ci, nil, nil),
		http.StatusOK, "CI operation", &read)
	if submit.Metadata.Uid != duplicate.Metadata.Uid || submit.Metadata.Uid != read.Metadata.Uid ||
		read.Status == nil || read.Status.Phase != server.OperationPhaseSucceeded || read.Spec.SubjectRef.Uid != meta.Uid ||
		read.Spec.PlanRef == nil || *read.Spec.PlanRef != plan.Metadata.Uid {
		t.Fatal("CI submission was not one successful operation for the approved plan")
	}
	// A fresh key must not let the same digest acquire a different source SHA.
	conflict := post(path, wrong, idempotent())
	var changed server.ChangePlan
	decode(t, conflict, http.StatusCreated, "changed CI source plan", &changed)
	headers := idempotent()
	headers["If-Match"] = conflict.etag
	refused(t, post("/api/v1/change-plans/"+changed.Metadata.Uid.String()+"/apply", server.ApplyInput{}, headers),
		http.StatusConflict, "E-PLAN-003")
	hidden(t, post(r.appPath()+"/releases/plan", map[string]any{
		"baseGeneration": meta.Generation, "oci": map[string]string{"digest": digest},
	}, idempotent()))
	if len(r.runningOn(t, r.node)) != 0 {
		t.Fatal("CI submission started a workload before owner approval")
	}
	r.checkCISubmission(t, input, plan, submit)
	assertRoleCanaries(t, s)
}

func (r *deployTenant) checkCISubmission(t *testing.T, input server.ArtifactPlan, plan server.ChangePlan, submit server.Operation) {
	t.Helper()
	s := r.stack
	var count int
	require(t, s.admin.QueryRow(t.Context(), `SELECT count(*) FROM codename.operations o
JOIN codename.change_plans p ON (p.org_id,p.id,p.plan_digest)=(o.org_id,o.plan_id,o.plan_digest)
WHERE o.org_id=$1 AND o.action='planArtifactSubmit' AND p.actor_kind='ci'`, s.org).Scan(&count))
	if count != 1 {
		t.Fatalf("CI submissions after replay and refusals = %d, want 1", count)
	}
	var artifacts server.ArtifactPage
	decode(t, r.owner.get(t, "submitted images", r.environment+"/artifacts?applicationRef="+r.application),
		http.StatusOK, "artifact list", &artifacts)
	if len(artifacts.Items) != 1 || artifacts.Items[0].Metadata.Uid != plan.Metadata.Uid ||
		artifacts.Items[0].Spec.Digest != input.Digest || artifacts.Items[0].Spec.SourceSha == nil ||
		*artifacts.Items[0].Spec.SourceSha != *input.SourceSha {
		t.Fatal("the registered artifact does not match the CI submission")
	}
	release := r.releaseImage(t, input.Digest)
	s.waitProductOperation(t, release.Metadata.Uid, server.OperationPhaseSucceeded)
	r.assertRunningDigest(t, input.Digest)
	var revisions server.RevisionPage
	decode(t, r.owner.get(t, "owner-approved revision", r.appPath()+"/revisions"), http.StatusOK, "revision list", &revisions)
	if len(revisions.Items) != 1 {
		t.Fatalf("deployed revisions = %d, want 1", len(revisions.Items))
	}
	revision := revisions.Items[0]
	if revision.Spec.ApplicationRef != submit.Spec.SubjectRef.Uid ||
		!slices.Equal(revision.Spec.ArtifactRefs, []server.UID{artifacts.Items[0].Metadata.Uid}) ||
		revision.Spec.SourceSha == nil || *revision.Spec.SourceSha != *input.SourceSha {
		t.Fatal("the deployed revision lost the submitted app, artifact or source SHA")
	}
	t.Log("CI 범위 토큰의 동일 요청 재전송, 승인 앱·SHA·산출물과 태그 이동 뒤 실행 digest 일치 확인")
}
