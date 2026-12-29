-- name: ListMemberOrganizations :many
SELECT org_id FROM memberships
WHERE user_id = sqlc.arg(subject_id) AND revoked_at IS NULL AND role = 'admin'
ORDER BY org_id;

-- name: ReadHierarchyOrganization :one
SELECT id, name::text AS name, generation::bigint AS generation,
       policy_generation::bigint AS version, ai_write_disabled, created_at, updated_at
FROM organizations
WHERE installation_id = sqlc.arg(installation_id) AND id = sqlc.arg(org_id);

-- name: ReadHierarchyProjects :many
SELECT id, name::text AS name, generation::bigint AS generation, created_at, updated_at
FROM projects
WHERE org_id = sqlc.arg(org_id)
  AND (sqlc.narg(id)::uuid IS NULL OR id = sqlc.narg(id))
  AND (sqlc.narg(after_id)::uuid IS NULL OR id > sqlc.narg(after_id))
ORDER BY id LIMIT sqlc.arg(page_limit);

-- name: ReadHierarchyEnvironments :many
SELECT id, name::text AS name, generation::bigint AS generation, policy_generation::bigint AS version,
       created_at, updated_at, protected, mutable_keys, confirmation_risks::text[] AS confirmation_risks
FROM environments
WHERE environments.org_id = sqlc.arg(org_id) AND environments.project_id = sqlc.arg(project_id)
  AND NOT EXISTS (
      SELECT FROM preview_instances retired
      WHERE (retired.org_id, retired.environment_id) = (environments.org_id, environments.id)
        AND retired.retired_at IS NOT NULL)
  AND (sqlc.narg(id)::uuid IS NULL OR environments.id = sqlc.narg(id))
  AND (sqlc.narg(after_id)::uuid IS NULL OR environments.id > sqlc.narg(after_id))
ORDER BY id LIMIT sqlc.arg(page_limit);

-- name: ReadHierarchyApplications :many
SELECT a.id, a.name::text AS name, a.generation::bigint AS generation, a.resource_version::bigint AS version,
       a.created_at, a.updated_at, a.spec, coalesce(release.phase, 'Unknown')::text AS phase,
       coalesce(release.observed_generation, 0)::bigint AS observed_generation,
       checkpoint.payload AS retained_checkpoint,
       coalesce(git.head_sha, '')::text AS trigger_sha,
       git.operation_id AS trigger_operation_id,
       coalesce(git.phase, '')::text AS trigger_phase,
       coalesce(git.deferred, false)::boolean AS trigger_deferred,
       -- Detail only. A list page must not fan out to hundreds of pulls per application.
       coalesce((SELECT jsonb_build_object('uid',g.id,'generation',g.generation,
           'spec',jsonb_build_object('applicationRef',g.application_id,'sourceRef',g.source_id,'placementGroupRef',g.placement_group_id,
                'variablesEnvironmentRef',g.variables_environment_id,'ttlSeconds',g.ttl_seconds,'maxActive',g.max_active,'enabled',g.enabled,'autoDeploy',g.auto_deploy)
                || CASE WHEN cardinality(g.runtime_keys)>0 THEN jsonb_build_object('runtimeKeys',g.runtime_keys) ELSE '{}'::jsonb END,
           'candidates',coalesce((
                SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('number',p.number,'phase',p.phase,
                    'headSha',p.head_sha,'generation',p.candidate_generation,'expiresAt',p.expires_at,'reason',p.reason,
                    'applicationRef',pr.application_id, 'environmentRef',pr.environment_id, 'operationRef',pw.operation_id,
                    'operationPhase',po.phase, 'failure',pw.failure_code,
                    'retirementGeneration',retiring.candidate_generation, 'retirementFailure',retiring.retire_failure,
                    'retirementBlockerRef',blocker.id, 'retirementBlockerPhase',blocker.phase,
                    'retirementOperationRef',stopped.id, 'retirementOperationPhase',stopped.phase, 'retiredAt',retiring.retired_at))
                    ORDER BY p.phase, p.number DESC)
                FROM (
                    (SELECT number, phase, head_sha, candidate_generation, expires_at, reason
                       FROM preview_pulls WHERE org_id=g.org_id AND group_id=g.id AND phase='active' ORDER BY number DESC LIMIT 100)
                    UNION ALL
                    -- Pending retirements still occupy runtime capacity. The
                    -- history limit must never hide them behind newer PRs.
                    (SELECT q.number,q.phase,q.head_sha,q.candidate_generation,q.expires_at,q.reason
                       FROM preview_pulls q
                      WHERE (q.org_id,q.group_id)=(g.org_id,g.id) AND q.phase='retired'
                        AND EXISTS (SELECT FROM preview_instances pending
                             WHERE (pending.org_id,pending.group_id,pending.number)=(q.org_id,q.group_id,q.number)
                               AND pending.revoked_at IS NOT NULL AND pending.retired_at IS NULL)
                      ORDER BY q.number DESC LIMIT 100)
                    UNION ALL
                    (SELECT q.number,q.phase,q.head_sha,q.candidate_generation,q.expires_at,q.reason
                       FROM preview_pulls q
                      WHERE (q.org_id,q.group_id)=(g.org_id,g.id) AND q.phase='retired'
                        AND NOT EXISTS (SELECT FROM preview_instances pending
                             WHERE (pending.org_id,pending.group_id,pending.number)=(q.org_id,q.group_id,q.number)
                               AND pending.revoked_at IS NOT NULL AND pending.retired_at IS NULL)
                      ORDER BY q.number DESC LIMIT 5)
                ) p
                LEFT JOIN preview_work pw ON (pw.org_id,pw.group_id,pw.number,pw.effect,pw.candidate_generation)
                    = (g.org_id,g.id,p.number,'deploy',p.candidate_generation)
                LEFT JOIN preview_instances pr ON (pr.org_id,pr.group_id,pr.number,pr.candidate_generation)
                    = (g.org_id,g.id,p.number,p.candidate_generation)
                LEFT JOIN operations po ON (po.org_id,po.id,po.subject_id)=(pr.org_id,pw.operation_id,pr.application_id)
                -- A new head can be waiting for its predecessor to stop. Never
                -- attach that predecessor's deployment or access to the new head.
                LEFT JOIN LATERAL (
                    SELECT r.application_id,r.observation_id,r.candidate_generation,r.retire_failure,r.stop_operation_id,r.retired_at
                      FROM preview_instances r
                     WHERE (r.org_id,r.group_id,r.number)=(g.org_id,g.id,p.number)
                       AND r.revoked_at IS NOT NULL AND r.candidate_generation<=p.candidate_generation
                       AND (r.retired_at IS NULL OR r.candidate_generation=p.candidate_generation)
                     ORDER BY r.candidate_generation DESC LIMIT 1
                ) retiring ON true
                LEFT JOIN operations stopped ON (stopped.org_id,stopped.id,stopped.subject_id)
                    =(g.org_id,retiring.stop_operation_id,retiring.application_id) AND stopped.authority='preview-retire'
                -- A previous generation may have been held before the first
                -- healthy revision. Never imply that an automatic stop has
                -- started or attach its operation to the replacement.
                LEFT JOIN operations blocker ON (blocker.org_id,blocker.subject_id,blocker.trigger_ref)
                    =(g.org_id,retiring.application_id,retiring.observation_id)
                   AND retiring.retired_at IS NULL AND retiring.stop_operation_id IS NULL
                   AND blocker.authority='github-trigger' AND blocker.action='planAppDeploy'
                   AND (blocker.phase='Held' OR (blocker.phase IN ('Failed','Cancelled','PartiallyApplied')
                       AND EXISTS (SELECT FROM assignments s WHERE (s.org_id,s.application_id)=(g.org_id,retiring.application_id)
                                   AND s.retired_at IS NULL)
                       AND NOT EXISTS (SELECT FROM placements pl JOIN release_placement_states rs
                                        ON (rs.org_id,rs.placement_id)=(pl.org_id,pl.id)
                                       WHERE (pl.org_id,pl.application_id)=(g.org_id,retiring.application_id)
                                         AND pl.archived_at IS NULL AND rs.last_healthy_revision_id IS NOT NULL)))
           ),'[]'::jsonb))
          FROM preview_groups g WHERE sqlc.narg(id)::uuid IS NOT NULL
              AND (g.org_id,g.project_id,g.application_id)=(a.org_id,a.project_id,a.id)), 'null'::jsonb)::jsonb AS preview_group,
       -- The declared placements' server-assigned IDs. Both arrays use the same
       -- order; a name is unique within its application.
       ARRAY(SELECT p.name::text FROM placements p
             WHERE p.org_id = a.org_id AND p.application_id = a.id AND p.archived_at IS NULL
             ORDER BY p.name)::text[] AS placement_names,
       ARRAY(SELECT p.id FROM placements p
             WHERE p.org_id = a.org_id AND p.application_id = a.id AND p.archived_at IS NULL
             ORDER BY p.name)::uuid[] AS placement_ids
FROM applications a
-- Correlate through the current approved ref and its exact observation.
-- Neither a push for a sibling app nor a superseded head is a deployment.
LEFT JOIN LATERAL (
    SELECT h.head_sha, op.id AS operation_id, op.phase::text AS phase, op.id IS NULL AS deferred
    FROM source_connections s
    JOIN trigger_observation_heads h ON (h.org_id,h.source_id) = (s.org_id,s.id)
        AND h.source_ref = CASE WHEN left(s.approved_branch,11) = 'refs/heads/' THEN s.approved_branch
            ELSE 'refs/heads/' || s.approved_branch END
    JOIN trigger_observations obs ON (obs.org_id,obs.source_id,obs.source_ref,obs.transition_no)
        = (h.org_id,h.source_id,h.source_ref,h.transition_no) AND obs.observed_sha = h.head_sha
    LEFT JOIN operations op ON (op.org_id,op.trigger_ref,op.subject_id) = (a.org_id,obs.id,a.id)
        AND op.project_id = a.project_id AND op.environment_id = a.environment_id
        AND op.authority = 'github-trigger' AND op.action = 'planAppDeploy'
    LEFT JOIN deferred_github_triggers d ON (d.org_id,d.application_id) = (a.org_id,a.id)
        AND (d.source_id,d.source_ref,d.transition_no,d.observation_id) = (s.id,h.source_ref,h.transition_no,obs.id)
    WHERE (s.org_id,s.id) = (a.org_id,a.source_id) AND (op.id IS NOT NULL OR d.observation_id IS NOT NULL)
    LIMIT 1
) git ON a.source_id IS NOT NULL
LEFT JOIN LATERAL (
    SELECT r.phase, r.observed_generation
    FROM releases r WHERE r.org_id = a.org_id AND r.application_id = a.id
    ORDER BY r.generation DESC, r.id DESC LIMIT 1
) release ON true
-- Apply the candidate filter after LIMIT so a newer cleanup hides old evidence.
LEFT JOIN LATERAL (
    SELECT e.payload FROM domain_events e
    WHERE e.org_id = a.org_id AND e.project_id = a.project_id AND e.environment_id = a.environment_id
      AND e.event_type = 'example.codename.release.checkpoint' AND e.source = 'application/' || a.id::text
    ORDER BY e.occurred_at DESC, e.id DESC LIMIT 1
) checkpoint ON jsonb_path_exists(checkpoint.payload, '$.Placements.*.Targets.*.Retained[*] ? (@.Candidate == true)')
WHERE a.org_id = sqlc.arg(org_id) AND a.project_id = sqlc.arg(project_id)
  AND a.environment_id = sqlc.arg(environment_id) AND a.archived_at IS NULL
  AND (sqlc.narg(id)::uuid IS NULL OR a.id = sqlc.narg(id))
  AND (sqlc.narg(after_id)::uuid IS NULL OR a.id > sqlc.narg(after_id))
ORDER BY a.id LIMIT sqlc.arg(page_limit);

-- name: CheckHierarchyParent :one
SELECT EXISTS (
    SELECT FROM projects p
    WHERE p.org_id = sqlc.arg(org_id) AND p.id = sqlc.arg(project_id)
      AND (sqlc.narg(environment_id)::uuid IS NULL OR EXISTS (
          SELECT FROM environments e
          WHERE e.org_id = p.org_id AND e.project_id = p.id AND e.id = sqlc.narg(environment_id)
      ))
) AS found;
