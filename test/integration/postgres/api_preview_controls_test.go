//go:build integration

package postgres_test

import (
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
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
