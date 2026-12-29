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
WHERE org_id = sqlc.arg(org_id) AND project_id = sqlc.arg(project_id)
  AND (sqlc.narg(id)::uuid IS NULL OR id = sqlc.narg(id))
  AND (sqlc.narg(after_id)::uuid IS NULL OR id > sqlc.narg(after_id))
ORDER BY id LIMIT sqlc.arg(page_limit);

-- name: ReadHierarchyApplications :many
SELECT a.id, a.name::text AS name, a.generation::bigint AS generation, a.resource_version::bigint AS version,
       a.created_at, a.updated_at, a.spec, coalesce(release.phase, 'Unknown')::text AS phase,
       coalesce(release.observed_generation, 0)::bigint AS observed_generation,
       checkpoint.payload AS retained_checkpoint,
       -- The declared placements' server-assigned IDs. Both arrays use the same
       -- order; a name is unique within its application.
       ARRAY(SELECT p.name::text FROM placements p
             WHERE p.org_id = a.org_id AND p.application_id = a.id AND p.archived_at IS NULL
             ORDER BY p.name)::text[] AS placement_names,
       ARRAY(SELECT p.id FROM placements p
             WHERE p.org_id = a.org_id AND p.application_id = a.id AND p.archived_at IS NULL
             ORDER BY p.name)::uuid[] AS placement_ids
FROM applications a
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
