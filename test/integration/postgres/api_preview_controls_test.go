//go:build integration

package postgres_test

import (
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// All settings changes use REST approval. Only GitHub lookup state is seeded.
func (b *imageBinding) checkPreviewControls(t *testing.T, app, source work.ID) {
	path := b.orgPath + "/projects/" + b.project.String() + "/environments"
	b.accepted(t, b.planned(t, path+"/plan", map[string]any{"name": "pr-variables", "baseGeneration": 0, "protected": true}))
	variables, _ := b.listed(t, path, "pr-variables")
	b.applySpec(t, declaration("PlacementGroup", "pr-test", map[string]any{
		"runtime": "docker", "targetRefs": []map[string]string{{"kind": "Server", "uid": b.server.String()}},
	}))
	group, _ := b.listed(t, b.orgPath+"/placement-groups", "pr-test")
	settings := map[string]any{
		"applicationRef": app.String(), "sourceRef": source.String(), "placementGroupRef": group.String(), "variablesEnvironmentRef": b.environment.String(),
		"ttlSeconds": 7200, "maxActive": 2, "enabled": true,
	}
	doc := declaration("PreviewGroup", "built", settings)
	create := map[string]any{"documents": []any{doc}, "baseGenerations": map[string]int{"PreviewGroup/built": 0}}
	b.refused(t, b.env+"/spec/plan", create, 422, "E-REQ-006")
	settings["variablesEnvironmentRef"] = variables.String()
	settings["placementGroupRef"] = b.group.String()
	b.refused(t, b.env+"/spec/plan", create, 422, "E-REQ-006")
	settings["placementGroupRef"] = group.String()
	b.applySpec(t, doc)
	read := func(enabled bool, generation int) *server.PreviewGroupStatus {
		t.Helper()
		var result server.Application
		b.call(t, false, "GET", b.env+"/applications/"+app.String(), b.bearer, nil, 200, &result)
		if result.Status == nil || result.Status.PreviewGroup == nil {
			t.Fatal("preview settings missing from application detail")
		}
		g := result.Status.PreviewGroup
		if g.Generation != generation || g.Spec.Enabled != enabled || work.ID(g.Spec.SourceRef) != source ||
			work.ID(g.Spec.VariablesEnvironmentRef) != variables || work.ID(g.Spec.PlacementGroupRef) != group {
			t.Fatalf("preview settings mismatch at generation %d", generation)
		}
		return g
	}
	configured := read(true, 1)
	b.checkPreviewExport(t, app)
	if len(configured.Candidates) != 0 {
		t.Fatal("unexpected initial PR candidates")
	}
	id := work.ID(configured.Uid).String()
	b.exec(t, `INSERT INTO codename.preview_pulls
 (org_id,group_id,number,phase,candidate_generation,head_sha,observed_fence_no,lookup_fence_no,lookup_expires_at,lookup_pending,expires_at)
 VALUES($1,$2,42,'active',3,repeat('b',40),4,5,now()+interval '30 seconds',true,now()+interval '2 hours'),
 ($1,$2,45,'absent',0,NULL,0,1,now()+interval '30 seconds',true,NULL)`, b.org.String(), id)
	live := read(true, 1)
	if len(live.Candidates) != 1 || live.Candidates[0].Number != 42 || live.Candidates[0].ExpiresAt == nil {
		t.Fatal("wrong active PR details")
	}
	settings["maxActive"] = 3
	b.applySpec(t, doc)
	read(true, 2)
	settings["enabled"] = false
	b.applySpec(t, doc)
	stopped := read(false, 3)
	if len(stopped.Candidates) != 1 || stopped.Candidates[0].Reason == nil || *stopped.Candidates[0].Reason != "disabled" ||
		stopped.Candidates[0].ExpiresAt != nil || stopped.Candidates[0].Generation != 3 {
		t.Fatal("retirement must preserve the observed generation")
	}
	var retired, lookups int
	require(t, b.admin.QueryRow(b.ctx, `SELECT
  (SELECT count(*) FROM codename.preview_work WHERE org_id=$1 AND group_id=$2 AND number=42 AND effect='retire' AND candidate_generation=3 AND observed_fence_no=4),
  (SELECT count(*) FROM codename.preview_pulls WHERE org_id=$1 AND group_id=$2 AND (lookup_expires_at IS NOT NULL OR lookup_pending))`, b.org.String(), id).Scan(&retired, &lookups))
	if retired != 1 || lookups != 0 {
		t.Fatalf("retire=%d live lookups=%d", retired, lookups)
	}
	settings["enabled"] = true
	b.applySpec(t, doc)
	if reopened := read(true, 4); len(reopened.Candidates) != 1 || reopened.Candidates[0].Phase != "retired" {
		t.Fatal("resume must wait for a fresh observation")
	}
	settings["enabled"] = false
	b.applySpec(t, doc)
	read(false, 5)
}

func (b *imageBinding) checkPreviewExport(t *testing.T, app work.ID) {
	t.Helper()
	var bundle server.Bundle
	b.call(t, false, "GET", b.env+"/spec/export", b.bearer, nil, 200, &bundle)
	if bundle.PreviewGroups == nil || len(*bundle.PreviewGroups) != 1 ||
		work.ID((*bundle.PreviewGroups)[0].Spec.ApplicationRef) != app {
		t.Fatal("preview settings did not survive environment export")
	}
	for _, item := range bundle.Documents {
		group, err := item.AsPreviewGroupDeclaration()
		if err == nil && group.Kind == "PreviewGroup" {
			t.Fatal("legacy document list contains a preview group")
		}
	}
}

func (b *imageBinding) checkAutomaticPreview(t *testing.T, app, source work.ID) {
	group, _ := b.listed(t, b.orgPath+"/placement-groups", "pr-test")
	variables, _ := b.listed(t, b.orgPath+"/projects/"+b.project.String()+"/environments", "pr-variables")
	settings := map[string]any{"applicationRef": app.String(), "sourceRef": source.String(), "placementGroupRef": group.String(),
		"variablesEnvironmentRef": variables.String(), "ttlSeconds": 7200, "maxActive": 3, "enabled": true, "autoDeploy": true}
	doc := declaration("PreviewGroup", "built", settings)
	b.applySpec(t, doc)
	actor, err := model.NewSubject(model.SubjectID(b.installation), model.SubjectSystem)
	require(t, err)
	f := previewFixture{ctx: b.ctx, admin: b.admin, store: b.store, installation: b.installation, org: b.org, source: source, actor: actor}
	head := ports.PullRequestObservation{Number: 65, Open: true, BaseRepositoryID: 34, HeadRepositoryID: 34, BaseBranch: "stable", Head: strings.Repeat("e", 40)}
	if !f.observe(t, head).Admitted {
		t.Fatal("preview head was not accepted")
	}
	// Keep the initial signing lock as part of this independent subtest.
	b.exec(t, "UPDATE codename.installations SET issuance_locked=true WHERE id=$1", b.installation)
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, actor.ID()))
	var premature int
	require(t, b.admin.QueryRow(b.ctx, "SELECT count(*) FROM codename.preview_instances WHERE org_id=$1", b.org).Scan(&premature))
	if premature != 0 {
		t.Fatal("previews ran while issuance was locked")
	}
	b.exec(t, "UPDATE codename.installations SET issuance_locked=false WHERE id=$1", b.installation)
	for range 2 {
		require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, actor.ID()))
	}
	var detail server.Application
	b.call(t, false, "GET", b.env+"/applications/"+app.String(), b.bearer, nil, 200, &detail)
	g := detail.Status.PreviewGroup
	if g == nil || len(g.Candidates) == 0 || g.Candidates[0].Number != 65 {
		t.Fatal("missing accepted candidate")
	}
	row := g.Candidates[0]
	if row.OperationRef == nil || row.EnvironmentRef == nil || row.ApplicationRef == nil {
		var failure string
		require(t, b.admin.QueryRow(b.ctx, "SELECT coalesce(failure_code,'none') FROM codename.preview_work WHERE org_id=$1 AND number=65", b.org).Scan(&failure))
		t.Fatalf("no isolated operation, reason=%s", failure)
	}
	if work.ID(*row.ApplicationRef) == app || work.ID(*row.EnvironmentRef) == b.environment {
		t.Fatal("preview reuses the template")
	}
	var count int
	require(t, b.admin.QueryRow(b.ctx, `SELECT count(*) FROM codename.preview_instances i
 JOIN codename.environments e ON (e.org_id,e.id)=(i.org_id,i.environment_id)
 JOIN codename.operations o ON (o.org_id,o.subject_id,o.trigger_ref)=(i.org_id,i.application_id,i.observation_id)
 JOIN codename.change_plans p ON (p.org_id,p.id)=(o.org_id,o.plan_id)
 WHERE i.org_id=$1 AND i.number=65 AND i.application_id=$2 AND e.protected AND e.name LIKE 'preview-pr-65-%'
 AND o.id=$3 AND o.authority='github-trigger' AND p.runbuild_source->'Git'->'Revision'->>'Ref'='refs/pull/65/head'
 AND p.runbuild_source->'Git'->>'PreviewBase'='stable'`, b.org, work.ID(*row.ApplicationRef), work.ID(*row.OperationRef)).Scan(&count))
	if count != 1 {
		t.Fatal("preview approval not bound to its isolated application")
	}
	head.Open = false
	if !f.observe(t, head).Admitted {
		t.Fatal("close did not retire the preview")
	}
	require(t, b.admin.QueryRow(b.ctx, "SELECT count(*) FROM codename.preview_instances WHERE org_id=$1 AND revoked_at IS NOT NULL AND number=65", b.org).Scan(&count))
	if count != 1 {
		t.Fatal("retired preview could still advance")
	}
	b.checkQueuedPreviewRetirement(t, work.ID(*row.ApplicationRef), work.ID(*row.EnvironmentRef), work.ID(*row.OperationRef))
	settings["enabled"], settings["autoDeploy"] = false, false
	b.applySpec(t, doc)
}

func (b *imageBinding) checkQueuedPreviewRetirement(t *testing.T, app, environment, operation work.ID) {
	t.Helper()
	retire := func() {
		t.Helper()
		require(t, b.store.ReconcilePreviewRetirements(b.ctx, b.installation))
	}
	b.exec(t, "UPDATE codename.installations SET issuance_locked=true WHERE id=$1", b.installation)
	retire()
	var phase string
	require(t, b.admin.QueryRow(b.ctx, "SELECT phase FROM codename.operations WHERE org_id=$1 AND id=$2", b.org, operation).Scan(&phase))
	if phase != "Queued" {
		t.Fatal("retirement ran while issuance was locked")
	}
	b.exec(t, "UPDATE codename.installations SET issuance_locked=false WHERE id=$1", b.installation)
	retire()
	retire()
	var cleaned bool
	require(t, b.admin.QueryRow(b.ctx, `SELECT EXISTS (
 SELECT FROM codename.preview_instances pr
 JOIN codename.operations o ON (o.org_id,o.subject_id,o.trigger_ref)=(pr.org_id,pr.application_id,pr.observation_id)
 JOIN codename.applications a ON (a.org_id,a.id)=(pr.org_id,pr.application_id)
 JOIN codename.preview_work w ON (w.org_id,w.group_id,w.number,w.candidate_generation)=
      (pr.org_id,pr.group_id,pr.number,pr.candidate_generation)
 WHERE pr.org_id=$1 AND pr.application_id=$2 AND o.id=$3 AND o.phase='Cancelled' AND o.cancel_requested_at IS NOT NULL
   AND pr.retired_at=a.archived_at AND pr.stop_operation_id IS NULL AND w.effect='retire' AND w.consumed_at IS NOT NULL
)`, b.org, app, operation).Scan(&cleaned))
	if !cleaned {
		t.Fatal("unstarted preview was not cancelled, archived and acknowledged")
	}
	path := b.orgPath + "/projects/" + b.project.String() + "/environments/"
	b.call(t, false, "GET", path+environment.String(), b.bearer, nil, 404, nil)
	b.call(t, false, "GET", b.env, b.bearer, nil, 200, nil)
}
