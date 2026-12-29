-- name: ReadDockerServiceObservations :many
-- A process counter belongs to the applied instance of an active slot. The
-- journal's restart ordinal selects that instance, never its restart count.
WITH observed AS (
    SELECT p.application_id, svc.name::text AS service_name, slot.target_id, w.observed_at,
           w.observation->>'ready' = 'true' AND w.observation->>'data_reachable' = 'true'
             AND w.observation->>'last_exit_code' IS NULL AND w.observation->>'oom_killed' IS DISTINCT FROM 'true' AS ready,
           coalesce((w.observation->>'restart_count')::bigint, 0) AS restarts,
           CASE WHEN (w.observation->>'last_exit_code')::bigint BETWEEN 0 AND 255
                THEN (w.observation->>'last_exit_code')::integer END AS last_exit_code,
           coalesce(w.observation->>'oom_killed' = 'true', false) AS oom_killed
    FROM placements p
    JOIN services svc ON (svc.org_id,svc.id) = (p.org_id,p.service_id)
    JOIN placement_groups g ON (g.org_id,g.id) = (p.org_id,p.group_id) AND g.runtime = 'docker'
    JOIN assignments slot ON (slot.org_id,slot.placement_id,slot.active_group_id) = (p.org_id,p.id,p.group_id)
    JOIN release_placement_states active ON (active.org_id,active.placement_id) = (p.org_id,p.id)
    JOIN LATERAL (
        SELECT st.applied_restart_ordinal
        FROM release_target_states st
        JOIN releases r ON (r.org_id,r.id) = (st.org_id,st.release_id)
        WHERE (st.org_id,st.placement_id,st.target_id) = (p.org_id,p.id,slot.target_id)
          AND st.serving_revision_id = active.active_revision_id AND st.phase = 'Ready'
        ORDER BY r.generation DESC, st.observed_at DESC, st.release_id LIMIT 1
    ) current_slot ON true
    JOIN agents a ON (a.org_id,a.target_id) = (slot.org_id,slot.target_id)
        AND a.approved_at IS NOT NULL AND a.revoked_at IS NULL AND a.approved_roles = ARRAY['workload']::agent_role[]
    JOIN agent_progress_checkpoints c ON (c.org_id,c.agent_id,c.enrollment_generation,c.trust_generation)
        = (a.org_id,a.id,a.enrollment_generation,a.trust_generation)
        AND c.docker_workload_capable AND c.docker_workload_lease_until > statement_timestamp()
    JOIN resource_observations w ON (w.org_id,w.target_id,w.agent_id,w.trust_generation,w.report_session_id)
        = (a.org_id,a.target_id,a.id,a.trust_generation,c.active_session_id)
        AND w.observation->>'resource_id' = svc.id::text
        AND w.observation->>'placement_id' = p.id::text AND w.observation->>'slot' = slot.slot::text
        AND w.observation->>'revision_id' = active.active_revision_id::text
        AND w.observation->>'restart_ordinal' = current_slot.applied_restart_ordinal::text
        AND w.observed_at >= statement_timestamp() - interval '2 minutes'
    WHERE p.org_id = sqlc.arg(org_id) AND p.project_id = sqlc.arg(project_id) AND p.environment_id = sqlc.arg(environment_id)
      AND p.application_id = ANY(sqlc.arg(application_ids)::uuid[]) AND p.archived_at IS NULL
)
-- Sum counters across current replicas. Report a single exit and its OOM
-- flag from the most recently observed exited replica, including exit 0.
SELECT DISTINCT ON (application_id, service_name) application_id, service_name,
       (max(observed_at) OVER service)::timestamptz AS observed_at,
       (count(*) FILTER (WHERE ready) OVER service)::integer AS ready_replicas,
       (sum(restarts) OVER service)::bigint AS restarts,
       coalesce(last_exit_code, -1)::integer AS exit_code, oom_killed::boolean AS oom_killed
FROM observed
WINDOW service AS (PARTITION BY application_id, service_name)
ORDER BY application_id, service_name, (last_exit_code IS NULL), observed.observed_at DESC, target_id;
