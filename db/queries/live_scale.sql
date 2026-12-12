-- name: ReadLiveScaleBoundary :one
WITH members AS (
    SELECT t.id, t.server_id,
           a.trust_generation = i.trust_generation AND c.docker_workload_lease_until > statement_timestamp()
           AND ((t.runtime='docker' AND a.approved_roles=ARRAY['workload']::agent_role[] AND c.docker_workload_capable
                AND host.decommissioned_at IS NULL AND NOT host.isolation_degraded AND 'workload'=ANY(host.roles))
             OR (t.runtime='kubernetes' AND a.approved_roles=ARRAY['cluster-connector']::agent_role[]
                AND c.kubernetes_replicas_capable AND cluster.decommissioned_at IS NULL AND EXISTS (
                  SELECT FROM cluster_bindings b WHERE (b.org_id,b.project_id,b.environment_id,b.cluster_id)
                    =(selected.org_id,selected.project_id,selected.environment_id,t.cluster_id)
                ))) AS ready
    FROM placements selected
    JOIN organizations org ON org.id=selected.org_id
    JOIN installations i ON i.id=org.installation_id
    JOIN placement_group_targets gt ON (gt.org_id,gt.group_id)=(selected.org_id,selected.group_id)
    JOIN targets t ON (t.org_id,t.id)=(gt.org_id,gt.target_id)
    JOIN agents a ON (a.org_id,a.target_id)=(t.org_id,t.id) AND a.revoked_at IS NULL AND a.approved_at IS NOT NULL
    LEFT JOIN agent_progress_checkpoints c ON (c.org_id,c.agent_id,c.enrollment_generation,c.trust_generation)
      = (a.org_id,a.id,a.enrollment_generation,a.trust_generation)
    LEFT JOIN servers host ON (host.org_id,host.id)=(t.org_id,t.server_id)
    LEFT JOIN clusters cluster ON (cluster.org_id,cluster.id)=(t.org_id,t.cluster_id)
    WHERE (selected.org_id,selected.id)=(sqlc.arg(org_id),sqlc.arg(placement_id))
)
SELECT p.id, g.runtime::text AS runtime, s.availability, p.server_pin,
    EXISTS (SELECT FROM service_volume_mounts v WHERE (v.org_id,v.service_id)=(p.org_id,s.id)) AS mounted,
    EXISTS (SELECT FROM revision_secrets rs WHERE (rs.org_id,rs.revision_id)=(p.org_id,st.active_revision_id)) AS has_secrets,
    COALESCE(st.active_revision_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS revision,
    -- Keep each serving Docker slot on its host. An offline occupied host
    -- cannot be replaced by an extra idle one in the candidate count.
    (SELECT CASE
        WHEN count(*) <> count(DISTINCT m.id) THEN 0
        WHEN g.runtime='kubernetes' AND count(*) = 1 THEN count(*) FILTER (WHERE m.ready)
        WHEN g.runtime='docker' AND NOT EXISTS (
            SELECT FROM assignments slot
            WHERE (slot.org_id,slot.placement_id)=(p.org_id,p.id) AND slot.retired_at IS NULL
              AND NOT EXISTS (SELECT FROM members active WHERE active.id=slot.target_id AND active.ready)
        ) THEN count(DISTINCT m.server_id) FILTER (WHERE m.ready)
        ELSE 0 END FROM members m)::bigint AS ready_targets
FROM placements p
JOIN placement_groups g ON g.org_id = p.org_id AND g.id = p.group_id
JOIN services s ON s.org_id = p.org_id AND s.id = p.service_id
LEFT JOIN release_placement_states st ON st.org_id = p.org_id AND st.placement_id = p.id
JOIN placement_group_grants grant_row ON (grant_row.org_id,grant_row.project_id,grant_row.environment_id,grant_row.group_id)
    = (p.org_id,p.project_id,p.environment_id,p.group_id)
WHERE p.org_id = sqlc.arg(org_id) AND p.application_id = sqlc.arg(app_id) AND p.id = sqlc.arg(placement_id);

-- name: SaveLiveScaleSpec :execrows
UPDATE applications SET spec = sqlc.arg(spec), spec_digest = sqlc.arg(spec_digest)
WHERE org_id = sqlc.arg(org_id) AND id = sqlc.arg(app_id) AND generation = sqlc.arg(generation)::bigint AND archived_at IS NULL;

-- name: ApprovedLiveScaleStillCurrent :one
SELECT EXISTS (
    SELECT FROM operations o
    JOIN change_plans plan ON plan.org_id = o.org_id AND plan.id = o.plan_id AND plan.plan_digest = o.plan_digest
    JOIN releases r ON r.org_id = o.org_id AND r.id = o.release_id AND r.application_id = o.subject_id
    JOIN applications a ON a.org_id = r.org_id AND a.id = r.application_id
    JOIN release_placements rp ON rp.org_id = r.org_id AND rp.release_id = r.id
    JOIN placements p ON p.org_id = rp.org_id AND p.id = rp.placement_id
    JOIN services svc ON svc.org_id = p.org_id AND svc.id = p.service_id
    JOIN operation_steps step ON step.org_id = o.org_id AND step.operation_id = o.id AND step.step_no = sqlc.arg(step_no)
    JOIN placement_group_targets gt ON gt.org_id = p.org_id AND gt.group_id = p.group_id AND gt.target_id = step.target_id
    JOIN agents agent ON agent.org_id = step.org_id AND agent.id = step.agent_id AND agent.target_id = gt.target_id
    WHERE o.org_id = sqlc.arg(org_id) AND o.id = sqlc.arg(operation_id) AND o.action = 'planAppScale'
      AND o.project_id = a.project_id AND o.environment_id = a.environment_id
      AND o.cancel_requested_at IS NULL AND o.finished_at IS NULL AND o.phase <> 'Held'
      AND plan.phase = 'Applied' AND r.revision_id = sqlc.arg(revision_id)
      AND a.archived_at IS NULL AND r.generation = a.generation AND r.generation - 1 = plan.base_generation
      AND p.id = sqlc.arg(placement_id) AND p.id::text = plan.typed_input->>'placementRef'
      AND p.desired_replicas::text = plan.typed_input->>'replicas' AND svc.availability = 'replicated'
      AND agent.revoked_at IS NULL AND agent.approved_at IS NOT NULL AND agent.trust_generation = o.trust_generation
);

-- name: AuditLiveScaleSettlement :exec
INSERT INTO audit_events (org_id, public_id, subject_actor, operation_id, plan_id, request_id, action, result, safe_fields)
SELECT o.org_id, gen_random_uuid(), o.actor_id, o.id, o.plan_id, o.id, 'operation.scale',
       CASE WHEN o.phase = 'Succeeded' THEN 'completed' ELSE 'failed' END,
       jsonb_build_object('phase', o.phase::text, 'releaseRef', o.release_id)
FROM operations o
WHERE o.org_id = sqlc.arg(org_id) AND o.id = sqlc.arg(id) AND o.action = 'planAppScale' AND o.finished_at IS NOT NULL;
