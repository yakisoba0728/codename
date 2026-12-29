//go:build integration

package postgres_test

import (
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
)

func (lab *scaleWorker) spareDockerHost(t *testing.T, ready bool) {
	t.Helper()
	tag, err := lab.admin.Exec(lab.ctx, `UPDATE codename.agent_progress_checkpoints checkpoint
SET docker_workload_capable=$4
FROM codename.agents agent JOIN codename.placement_group_targets member
  ON (member.org_id,member.target_id)=(agent.org_id,agent.target_id)
JOIN codename.placements p ON (p.org_id,p.group_id)=(member.org_id,member.group_id)
WHERE (checkpoint.org_id,checkpoint.agent_id)=(agent.org_id,agent.id)
  AND (p.org_id,p.id)=($1,$2) AND member.target_id<>$3`, lab.orgID(), lab.placement, lab.firstHost, ready)
	require(t, err)
	if tag.RowsAffected() != 1 {
		t.Fatal("expected exactly one spare Docker host")
	}
}

// Exercise the single-placement boundary before introducing the fixture's
// second, Kubernetes placement. The worker, signer, journal, and API are real.
func (lab *scaleWorker) stopAndResumeDocker(t *testing.T, connector work.ID, base int64) int64 {
	t.Helper()
	h := lab.hierarchyFixture
	_, err := h.admin.Exec(h.ctx, `UPDATE codename.placements SET archived_at=now() WHERE (org_id,id)=($1,$2)`,
		h.orgID(), connector)
	require(t, err)
	_, err = h.admin.Exec(h.ctx, `UPDATE codename.applications SET spec=spec #- '{placements,1}'
WHERE (org_id,id)=($1,$2)`, h.orgID(), h.app)
	require(t, err)
	deploy := h.plan(t, h.application+"/releases/plan", h.token, map[string]any{
		"baseGeneration": base, "revisionRef": lab.revision.String(), "placementRefs": []string{h.placement.String()},
	}, 201)
	initial := h.apply(t, deploy, h.token, "", nil, 202)
	lab.drive(t, work.ID(initial.Metadata.Uid), 0, 1)
	path := h.application + "/scale/plan"
	request := server.ScalePlan{BaseGeneration: base + 1, PlacementRef: server.UID(h.placement), Replicas: 0}
	stop := h.plan(t, path, h.token, request, 201)
	if stop.Status.Risk != "destructive" || !stop.Status.Irreversible || len(stop.Status.Diff) != 1 ||
		stop.Status.Diff[0].Before == nil || stop.Status.Diff[0].Before.Text != "1" ||
		stop.Status.Diff[0].After == nil || stop.Status.Diff[0].After.Text != "0" {
		t.Fatalf("unexpected stop review: %+v", stop.Status)
	}
	h.apply(t, stop, h.token, "", nil, 403)
	stopped := h.apply(t, stop, h.token, h.applyProof(t, stop, h.ref, h.app), nil, 202)
	lab.driveRemoving(t, work.ID(stopped.Metadata.Uid), 0, 0, 1)
	lab.replayRemoval(t, work.ID(stopped.Metadata.Uid), 0)
	lab.checkStopped(t, work.ID(stopped.Metadata.Uid), 1)
	request.BaseGeneration++
	h.plan(t, path, h.token, request, 422)
	request.Replicas = 1
	resume := h.plan(t, path, h.token, request, 201)
	started := h.apply(t, resume, h.token, "", nil, 202)
	lab.drive(t, work.ID(started.Metadata.Uid), 0, 1)
	var resumed, preserved bool
	require(t, h.admin.QueryRow(h.ctx, `
SELECT p.desired_replicas=1 AND p.issued_restart_ordinal=1 AND a.slot=1 AND s.serving_revision_id=$4
       AND s.applied_restart_ordinal=p.issued_restart_ordinal AND a.target_id=$5,
       EXISTS (SELECT FROM codename.assignments prior
               WHERE (prior.org_id,prior.placement_id)=(p.org_id,p.id)
                 AND prior.retired_at IS NOT NULL AND prior.id<>a.id AND prior.reservation_id<>a.reservation_id)
FROM codename.placements p
JOIN codename.assignments a ON (a.org_id,a.placement_id)=(p.org_id,p.id) AND a.retired_at IS NULL
JOIN codename.release_target_states s ON (s.org_id,s.placement_id,s.target_id,s.release_id)=(p.org_id,p.id,a.target_id,$3)
WHERE (p.org_id,p.id)=($1,$2)`, h.orgID(), h.placement, work.ID(started.Metadata.Uid), lab.revision, lab.firstHost).
		Scan(&resumed, &preserved))
	if !resumed || !preserved {
		t.Fatal("resume must use a fresh assignment and ordinal while preserving retirement history")
	}
	base = lab.retryDockerLifecycle(t, base+3)
	_, err = h.admin.Exec(h.ctx, `UPDATE codename.placements SET archived_at=NULL WHERE (org_id,id)=($1,$2)`,
		h.orgID(), connector)
	require(t, err)
	_, err = h.admin.Exec(h.ctx, `UPDATE codename.applications a
SET spec=jsonb_set(a.spec,'{placements}',r.immutable_spec->'placements')
FROM codename.revisions r WHERE (r.org_id,r.id)=($1,$2) AND (a.org_id,a.id)=(r.org_id,r.application_id)`,
		h.orgID(), lab.revision)
	require(t, err)
	return base
}

// Replan an interrupted stop with a gap at slot one. Never prepare an
// already retired slot or accept a resume before the second slot settles.
func (lab *scaleWorker) retryDockerLifecycle(t *testing.T, base int64) int64 {
	t.Helper()
	h := lab.hierarchyFixture
	lab.addHost(t)
	path := h.application + "/scale/plan"
	request := server.ScalePlan{BaseGeneration: base, PlacementRef: server.UID(h.placement), Replicas: 2}
	grow := h.plan(t, path, h.token, request, 201)
	grown := h.apply(t, grow, h.token, "", nil, 202)
	lab.drive(t, work.ID(grown.Metadata.Uid), 0, 2)
	request.BaseGeneration++
	request.Replicas = 0
	stop := h.plan(t, path, h.token, request, 201)
	require(t, h.admin.QueryRow(h.ctx, `SELECT target_id::text FROM codename.assignments
WHERE (org_id,placement_id,slot)=($1,$2,2) AND retired_at IS NULL`, h.orgID(), h.placement).Scan((*stringID)(&lab.rejectRemoval)))
	partial := h.apply(t, stop, h.token, h.applyProof(t, stop, h.ref, h.app), nil, 202)
	lab.driveRemoving(t, work.ID(partial.Metadata.Uid), 0, 0, 2)
	var intact bool
	require(t, h.admin.QueryRow(h.ctx, `SELECT r.phase='Mixed' AND p.desired_replicas=0 AND
    (SELECT count(*) FROM codename.assignments a WHERE (a.org_id,a.placement_id)=(p.org_id,p.id)
     AND a.retired_at IS NULL)=1 AND EXISTS (
     SELECT FROM codename.assignments a
     JOIN codename.runtime_reservations rr ON (rr.org_id,rr.id)=(a.org_id,a.reservation_id)
     WHERE (a.org_id,a.placement_id,a.slot,a.target_id)=(p.org_id,p.id,2,$4)
       AND a.retired_at IS NULL AND rr.released_at IS NULL)
FROM codename.releases r JOIN codename.placements p ON (p.org_id,p.application_id,p.id)=(r.org_id,r.application_id,$3)
WHERE (r.org_id,r.id)=($1,$2)`, h.orgID(), work.ID(partial.Metadata.Uid), h.placement, lab.rejectRemoval).Scan(&intact))
	if !intact {
		t.Fatal("a rejected stop must keep the exact outstanding assignment and reservation")
	}
	lab.rejectRemoval = work.ID{}
	request.BaseGeneration++
	request.Replicas = 1
	h.plan(t, path, h.token, request, 422)
	request.Replicas = 0
	retry := h.plan(t, path, h.token, request, 201)
	if len(retry.Status.Diff) != 1 || retry.Status.Diff[0].Before == nil || retry.Status.Diff[0].Before.Text != "1" ||
		retry.Status.Risk != "destructive" || !retry.Status.Irreversible {
		t.Fatalf("missing outstanding stop impact: %+v", retry.Status)
	}
	stopped := h.apply(t, retry, h.token, h.applyProof(t, retry, h.ref, h.app), nil, 202)
	lab.driveRemoving(t, work.ID(stopped.Metadata.Uid), 0, 0, 1)
	lab.replayRemoval(t, work.ID(stopped.Metadata.Uid), 1)

	// A rejected resume does not consume the ability to resume. Keep the
	// exact reservation and use a fresh ordinal for the second attempt.
	request.BaseGeneration++
	request.Replicas = 1
	resume := h.plan(t, path, h.token, request, 201)
	lab.rejectResume = true
	rejected := h.apply(t, resume, h.token, "", nil, 202)
	lab.drive(t, work.ID(rejected.Metadata.Uid), 0, 1)
	lab.rejectResume = false
	var reserved work.ID
	require(t, h.admin.QueryRow(h.ctx, `SELECT reservation_id::text FROM codename.assignments
WHERE (org_id,placement_id,slot)=($1,$2,1) AND retired_at IS NULL`, h.orgID(), h.placement).Scan((*stringID)(&reserved)))
	request.BaseGeneration++
	replan := h.plan(t, path, h.token, request, 201)
	resumed := h.apply(t, replan, h.token, "", nil, 202)
	lab.drive(t, work.ID(resumed.Metadata.Uid), 0, 1)
	var recovered bool
	require(t, h.admin.QueryRow(h.ctx, `SELECT s.applied_restart_ordinal=3 AND a.reservation_id=$4
FROM codename.assignments a JOIN codename.release_target_states s
ON (s.org_id,s.placement_id,s.target_id,s.release_id)=(a.org_id,a.placement_id,a.target_id,$3)
WHERE (a.org_id,a.placement_id,a.slot)=($1,$2,1) AND a.retired_at IS NULL`,
		h.orgID(), h.placement, work.ID(resumed.Metadata.Uid), reserved).Scan(&recovered))
	if !recovered {
		t.Fatal("resume retry did not reuse the reservation with the next ordinal")
	}
	return request.BaseGeneration + 1
}

func (lab *scaleWorker) checkStopped(t *testing.T, operation work.ID, removed int) {
	t.Helper()
	var reconciled, empty, audited bool
	var drains int
	require(t, lab.admin.QueryRow(lab.ctx, `
SELECT r.phase='Reconciled' AND r.active_revision_id IS NULL AND r.observed_generation=r.generation
       AND s.active_revision_id IS NULL AND s.last_healthy_revision_id=$4 AND p.desired_replicas=0,
       NOT EXISTS (SELECT FROM codename.assignments a
                   JOIN codename.runtime_reservations rr ON (rr.org_id,rr.id)=(a.org_id,a.reservation_id)
                   WHERE (a.org_id,a.placement_id)=(p.org_id,p.id)
                     AND (a.retired_at IS NULL OR rr.released_at IS NULL)),
       (SELECT count(*) FROM codename.audit_events e WHERE (e.org_id,e.operation_id)=(r.org_id,r.id)
        AND e.action='operation.scale' AND e.result='completed')=1,
       (SELECT count(*) FROM codename.release_target_states t WHERE (t.org_id,t.release_id)=(r.org_id,r.id)
        AND t.phase='Drain' AND t.serving_revision_id IS NULL)
FROM codename.releases r
JOIN codename.placements p ON (p.org_id,p.application_id,p.id)=(r.org_id,r.application_id,$3)
JOIN codename.release_placement_states s ON (s.org_id,s.placement_id)=(p.org_id,p.id)
WHERE (r.org_id,r.id)=($1,$2)`, lab.orgID(), operation, lab.placement, lab.revision).
		Scan(&reconciled, &empty, &audited, &drains))
	if !reconciled || !empty || !audited || drains != removed {
		t.Fatalf("stop reconciled=%t empty=%t audited=%t drains=%d/%d", reconciled, empty, audited, drains, removed)
	}
}
