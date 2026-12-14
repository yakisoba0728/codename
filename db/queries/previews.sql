-- name: BeginPullRequestLookup :one
INSERT INTO preview_pulls (org_id, group_id, number, lookup_fence_no, lookup_expires_at)
SELECT g.org_id, g.id, sqlc.arg(number)::integer, 1, clock_timestamp() + interval '30 seconds'
FROM preview_groups g JOIN organizations o ON o.id = g.org_id
WHERE g.org_id = sqlc.arg(org_id) AND g.source_id = sqlc.arg(source_id)
    AND o.installation_id = sqlc.arg(installation_id)
ON CONFLICT (org_id, group_id, number) DO UPDATE
SET lookup_fence_no = CASE WHEN preview_pulls.lookup_expires_at > statement_timestamp()
        THEN preview_pulls.lookup_fence_no ELSE preview_pulls.lookup_fence_no + 1 END,
    lookup_expires_at = CASE WHEN preview_pulls.lookup_expires_at > statement_timestamp()
        THEN preview_pulls.lookup_expires_at ELSE clock_timestamp() + interval '30 seconds' END,
    lookup_pending = COALESCE(preview_pulls.lookup_expires_at > statement_timestamp(), false)
RETURNING lookup_fence_no::bigint AS fence, lookup_expires_at, lookup_pending;

-- name: LockPreviewGroup :one
SELECT g.id, g.ttl_seconds, g.max_active, s.repository_id, s.approved_branch
FROM preview_groups g
JOIN source_connections s ON (s.org_id, s.id) = (g.org_id, g.source_id)
JOIN organizations o ON o.id = g.org_id
WHERE g.org_id = $1 AND g.source_id = $2 AND o.installation_id = sqlc.arg(installation_id)::uuid
FOR UPDATE OF g;

-- name: LockPreviewPull :one
SELECT phase, candidate_generation, head_sha, reason, expires_at,
    observed_fence_no::bigint AS observed_fence, lookup_fence_no::bigint AS fence,
    coalesce(lookup_expires_at > clock_timestamp(), false)::boolean AS live
FROM preview_pulls
WHERE org_id = $1 AND group_id = $2 AND number = $3
FOR UPDATE;

-- name: CountActivePreviews :one
SELECT count(*)::bigint FROM preview_pulls WHERE org_id = $1 AND group_id = $2 AND phase = 'active';

-- name: FinishPullRequestLookup :one
UPDATE preview_pulls
SET phase = $4, candidate_generation = $5, head_sha = $6, reason = $7, expires_at = $8, observed_fence_no = sqlc.arg(observed_fence)::bigint,
    lookup_fence_no = lookup_fence_no + CASE WHEN lookup_pending THEN 1 ELSE 0 END,
    lookup_expires_at = CASE WHEN lookup_pending THEN clock_timestamp() + interval '30 seconds' END,
    lookup_pending = false
WHERE org_id = $1 AND group_id = $2 AND number = $3
RETURNING lookup_fence_no::bigint AS fence, lookup_expires_at;

-- name: InsertPreviewWork :exec
INSERT INTO preview_work (org_id, group_id, number, effect, candidate_generation, head_sha, reason, observed_fence_no)
VALUES ($1, $2, $3, $4, $5, $6, $7, sqlc.arg(observed_fence)::bigint);

-- name: ReadPreviewVariablesPlacement :one
SELECT g.project_id AS variables_project_id, g.variables_environment_id, v.name::text AS variables_name,
    a.project_id AS application_project_id, a.environment_id AS application_environment_id
FROM preview_groups g
JOIN applications a ON (a.org_id, a.id) = (g.org_id, g.application_id)
JOIN environments v ON (v.org_id, v.project_id, v.id) = (g.org_id, g.project_id, g.variables_environment_id)
WHERE g.org_id = $1 AND g.id = $2;

-- name: ReadPreviewSecrets :many
SELECT ref.secret_key, ref.id AS secret_id, version.id AS version_id, version.version_no::bigint AS version_no
FROM preview_groups g
JOIN secret_refs ref ON (ref.org_id, ref.project_id, ref.environment_id) = (g.org_id, g.project_id, g.variables_environment_id)
JOIN LATERAL (
    SELECT v.id, v.version_no, v.revoked_at
    FROM secret_versions v WHERE (v.org_id, v.secret_id) = (ref.org_id, ref.id) AND v.purpose = 'runtime'
    ORDER BY v.version_no DESC LIMIT 1
) version ON true
WHERE g.org_id = $1 AND g.id = $2 AND ref.secret_key = ANY(sqlc.arg(keys)::text[])
    AND ref.archived_at IS NULL AND NOT ref.needs_review AND version.revoked_at IS NULL
ORDER BY ref.secret_key;
