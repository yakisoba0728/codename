//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/queue"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (h *hierarchyFixture) liveScaleAcceptance(t *testing.T) {
	placement, revision, base := h.seedLiveScale(t)
	_, err := h.admin.Exec(h.ctx, "UPDATE codename.installations SET issuance_locked=false WHERE id=$1", h.ref.InstallationID)
	require(t, err)
	// The hierarchy fixture rolls back through migration 0100 after this
	// test. Its pre-0100 key cannot hold a window of signed observations, and
	// the migrator cannot delete these tenant rows under forced RLS.
	t.Cleanup(func() {
		_, err := h.admin.Exec(h.ctx, `DELETE FROM codename.rollout_workload_evidence w USING codename.releases r
 WHERE (w.org_id,w.operation_id)=(r.org_id,r.id) AND (r.org_id,r.application_id)=($1,$2)`, h.orgID(), h.app)
		require(t, err)
	})
	lab := h.startScaleWorker(t, revision)
	base = lab.stopAndResumeDocker(t, placement, base)
	deploy := h.plan(t, h.application+"/releases/plan", h.token, map[string]any{
		"baseGeneration": base, "revisionRef": revision.String(),
		"placementRefs": []string{placement.String(), h.placement.String()},
	}, 201)
	initial := h.apply(t, deploy, h.token, "", nil, 202)
	lab.drive(t, work.ID(initial.Metadata.Uid), 1, 1)
	base++
	var incident work.ID
	require(t, h.admin.QueryRow(h.ctx, `SELECT origin_operation_id::text FROM codename.revisions WHERE (org_id,id)=($1,$2)`,
		h.orgID(), revision).Scan((*stringID)(&incident)))
	seedAdoptedTransition(t, h.ctx, h.admin, h.orgID(), incident, newFixtureID(t), 2, true)
	t.Cleanup(func() {
		_, err := h.admin.Exec(h.ctx, `UPDATE codename.operations SET phase='PartiallyApplied',reason=NULL,finished_at=clock_timestamp()
WHERE (org_id,id)=($1,$2) AND phase='Held'`, h.orgID(), incident)
		require(t, err)
	})
	request := server.ScalePlan{BaseGeneration: base, PlacementRef: server.UID(placement), Replicas: 2}
	path := h.application + "/scale/plan"
	docker := server.ScalePlan{BaseGeneration: base, PlacementRef: server.UID(h.placement), Replicas: 2}
	// The interrupted stop needed a second host. Leave exactly one ready
	// for the original capacity rejection and restore the other before growth.
	lab.spareDockerHost(t, false)
	h.plan(t, path, h.token, docker, 422)
	stop := request
	stop.Replicas = 0
	h.plan(t, path, h.token, stop, 422)
	stop.PlacementRef = server.UID(h.placement)
	h.plan(t, path, h.token, stop, 422)
	stale := h.plan(t, path, h.token, request, 201)
	lab.connectorSupport(t, false)
	h.apply(t, stale, h.token, "", nil, 422)
	h.plan(t, path, h.token, request, 422)
	lab.connectorSupport(t, true)
	scale := h.plan(t, path, h.token, request, 201)
	if len(scale.Status.Diff) == 0 || scale.Status.Diff[0].Before == nil || scale.Status.Diff[0].After == nil ||
		scale.Status.Diff[0].Before.Text != "1" || scale.Status.Diff[0].After.Text != "2" {
		t.Fatalf("승인된 스케일 차이가 없습니다: %+v", scale.Status.Diff)
	}
	operation := h.apply(t, scale, h.token, "", nil, 202)
	requireAdoptionHold(t, h.ctx, h.admin, h.orgID(), incident)
	if operation.Status == nil || operation.Status.Phase != "Queued" || operation.Status.ReleaseRef == nil {
		t.Fatalf("스케일 릴리스가 큐에 접수되지 않았습니다: %+v", operation.Status)
	}
	var desired int
	var queued bool
	var selectedRevision work.ID
	require(t, h.admin.QueryRow(h.ctx, `
SELECT p.desired_replicas, r.revision_id::text, EXISTS (
  SELECT FROM codename.outbox b WHERE b.org_id = o.org_id AND b.operation_id = o.id AND b.event_kind = 'operation.step'
)
FROM codename.operations o
JOIN codename.releases r ON r.org_id = o.org_id AND r.id = o.release_id
JOIN codename.release_placements rp ON rp.org_id = o.org_id AND rp.release_id = r.id
JOIN codename.placements p ON p.org_id = rp.org_id AND p.id = rp.placement_id
WHERE o.org_id = $1 AND o.id = $2 AND p.id = $3`, h.orgID(), work.ID(operation.Metadata.Uid), placement).
		Scan(&desired, (*stringID)(&selectedRevision), &queued))
	if desired != 2 || selectedRevision != revision || !queued {
		t.Fatal("스케일이 기존 리비전, 배치 및 outbox에 결속되지 않았습니다")
	}
	lab.drive(t, work.ID(operation.Metadata.Uid), 2, 0)
	request.BaseGeneration++
	request.Replicas = 1
	shrink := h.plan(t, path, h.token, request, 201)
	reduced := h.apply(t, shrink, h.token, "", nil, 202)
	lab.drive(t, work.ID(reduced.Metadata.Uid), 1, 0)
	lab.spareDockerHost(t, true)
	lab.addHost(t)
	docker.Replicas = 3
	docker.BaseGeneration = request.BaseGeneration + 1
	plan := h.plan(t, path, h.token, docker, 201)
	scaled := h.apply(t, plan, h.token, "", nil, 202)
	lab.drive(t, work.ID(scaled.Metadata.Uid), 0, 3)
	docker.BaseGeneration++
	docker.Replicas = 1
	var removedHost work.ID
	require(t, h.admin.QueryRow(h.ctx, `SELECT target_id::text FROM codename.assignments
WHERE (org_id,placement_id,slot)=($1,$2,2) AND retired_at IS NULL`, h.orgID(), h.placement).Scan((*stringID)(&removedHost)))
	shrunk := h.plan(t, path, h.token, docker, 201)
	partial := h.apply(t, shrunk, h.token, "", nil, 202)
	require(t, h.admin.QueryRow(h.ctx, `SELECT target_id::text FROM codename.assignments
WHERE (org_id,placement_id,slot)=($1,$2,3) AND retired_at IS NULL`, h.orgID(), h.placement).Scan((*stringID)(&lab.rejectRemoval)))
	lab.driveRemoving(t, work.ID(partial.Metadata.Uid), 0, 1, 2)
	lab.rejectRemoval = work.ID{}
	docker.BaseGeneration++
	retry := h.plan(t, path, h.token, docker, 201)
	if len(retry.Status.Diff) != 1 || retry.Status.Diff[0].Before == nil || retry.Status.Diff[0].Before.Text != "2" {
		t.Fatalf("남은 활성 슬롯 수가 재시도 계획과 다릅니다: %+v", retry.Status.Diff)
	}
	retired := h.apply(t, retry, h.token, "", nil, 202)
	lab.driveRemoving(t, work.ID(retired.Metadata.Uid), 0, 1, 1)
	lab.replayRemoval(t, work.ID(retired.Metadata.Uid), 5)
	var generation int64
	var closed, released, serving, kept, succeeded bool
	require(t, h.admin.QueryRow(h.ctx, `SELECT a.generation,p.desired_replicas,
  EXISTS (SELECT FROM codename.assignments s WHERE (s.org_id,s.placement_id,s.slot)=(p.org_id,p.id,2) AND s.target_id=$3 AND s.retired_at IS NOT NULL),
  NOT EXISTS (SELECT FROM codename.runtime_reservations r JOIN codename.assignments s ON (s.org_id,s.target_id,s.reservation_id)=(r.org_id,r.target_id,r.id)
              WHERE (s.org_id,s.placement_id,s.slot)=(p.org_id,p.id,2) AND r.released_at IS NULL),
  EXISTS (SELECT FROM codename.release_target_states t JOIN codename.operations o ON (o.org_id,o.release_id)=(t.org_id,t.release_id)
          WHERE (o.org_id,o.id)=(a.org_id,$4) AND t.phase='Ready' AND t.serving_revision_id=$5),
  (SELECT count(*) FROM codename.assignments s WHERE (s.org_id,s.placement_id)=(p.org_id,p.id) AND s.retired_at IS NULL)=1
    AND EXISTS (SELECT FROM codename.assignments s WHERE (s.org_id,s.placement_id,s.slot)=(p.org_id,p.id,1) AND s.target_id<>$3 AND s.retired_at IS NULL),
  EXISTS (SELECT FROM codename.operations o WHERE (o.org_id,o.id)=(a.org_id,$4) AND o.phase='Succeeded')
FROM codename.applications a JOIN codename.placements p ON (p.org_id,p.application_id)=(a.org_id,a.id)
WHERE (p.org_id,p.id)=($1,$2)`, h.orgID(), h.placement, removedHost, work.ID(retired.Metadata.Uid), revision).
		Scan(&generation, &desired, &closed, &released, &serving, &kept, &succeeded))
	if desired != 1 || !closed || !released || !serving || !kept || !succeeded {
		t.Fatalf("감축 결과 불일치: 복제 %d, 배정 종료 %t, 예약 해제 %t, 서비스 %t, 남은 슬롯 %t, 성공 %t", desired, closed, released, serving, kept, succeeded)
	}
	docker.BaseGeneration++
	h.plan(t, path, h.token, docker, 422)
	require(t, h.admin.QueryRow(h.ctx, `SELECT a.generation,p.desired_replicas FROM codename.applications a
JOIN codename.placements p ON (p.org_id,p.application_id)=(a.org_id,a.id)
WHERE (p.org_id,p.id)=($1,$2)`, h.orgID(), h.placement).Scan(&generation, &desired))
	if generation != docker.BaseGeneration || desired != 1 {
		t.Fatalf("거절한 요청으로 세대 또는 복제 수가 바뀌었습니다: %d, %d", generation, desired)
	}
}

func (h *hierarchyFixture) seedLiveScale(t *testing.T) (placement, revision work.ID, base int64) {
	t.Helper()
	// Restore the isolated fixture after the archive assertion. The test never
	// does this through an administrative endpoint.
	require(t, h.admin.QueryRow(h.ctx,
		"UPDATE codename.applications SET archived_at=NULL WHERE org_id=$1 AND id=$2 RETURNING generation",
		h.orgID(), h.app).Scan(&base))
	require(t, h.admin.QueryRow(h.ctx, "SELECT id::text FROM codename.revisions WHERE org_id=$1 AND application_id=$2",
		h.orgID(), h.app).Scan((*stringID)(&revision)))
	require(t, h.admin.QueryRow(h.ctx,
		"SELECT id::text FROM codename.placements WHERE org_id=$1 AND application_id=$2 AND name='k3s'",
		h.orgID(), h.app).Scan((*stringID)(&placement)))
	_, err := h.admin.Exec(h.ctx, `UPDATE codename.placements SET desired_replicas=1 WHERE (org_id,id)=($1,$2)`, h.orgID(), h.placement)
	require(t, err)
	_, err = h.admin.Exec(h.ctx, `UPDATE codename.applications a SET spec = jsonb_set(a.spec, '{placements}',
  jsonb_set(jsonb_set(a.spec->'placements','{0,replicas}','1'),'{0,rollout}','{"minReadySeconds":0}') ||
    jsonb_build_object('name', p.name::text, 'service', 'deploy-web', 'groupRef', p.group_id,
       'replicas', 1, 'rollout','{"minReadySeconds":1}'::jsonb))
FROM codename.placements p WHERE a.org_id = $1 AND a.id = $2 AND p.org_id = a.org_id AND p.id = $3`, h.orgID(), h.app, placement)
	require(t, err)
	_, err = h.admin.Exec(h.ctx, `UPDATE codename.revisions r SET immutable_spec=jsonb_set(a.spec,'{services,deploy-web}',
 '{"image":"registry.example.test/demo:v1","ports":[{"name":"http","port":8080,"protocol":"http"}]}'::jsonb)
FROM codename.applications a WHERE (a.org_id,a.id)=(r.org_id,r.application_id) AND (r.org_id,r.id)=($1,$2)`, h.orgID(), revision)
	require(t, err)
	_, err = h.admin.Exec(h.ctx, `INSERT INTO codename.cluster_bindings(org_id,project_id,environment_id,cluster_id,namespace,gateway_namespace,gateway_name,gateway_listener)
SELECT org_id,$2,$3,id,'scale-workload','scale-gateway','scale-test','https' FROM codename.clusters WHERE org_id=$1 AND name='rest-deploy-k'`, h.orgID(), h.ref.ProjectID, h.ref.EnvironmentID)
	require(t, err)
	return placement, revision, base
}

func migrateFixtureQueue(t *testing.T, ctx context.Context, admin *pgx.Conn, installation work.ID) {
	t.Helper()
	config, err := pgxpool.ParseConfig(admin.Config().ConnString())
	require(t, err)
	config.ConnConfig.RuntimeParams["role"] = "codename_migrator"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require(t, err)
	defer pool.Close()
	require(t, queue.Migrate(ctx, pool))
	acl := strings.ReplaceAll(read(t, "../../../db/river-access.sql"), ":'INSTALLATION_ID'", fmt.Sprintf("'%s'", installation))
	_, err = pool.Exec(ctx, acl)
	require(t, err)
}
