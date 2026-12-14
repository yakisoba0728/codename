-- name: ReadBackupScheduleHistory :many
-- An unfinished create that is not held blocks the next slot for one interval, so a lost
-- delivery cannot stop the schedule. Times use the database clock of every scheduler.
SELECT p.id, p.created_at,
    last.completed_at::timestamptz AS last_success,
    EXISTS (
        SELECT FROM operations o
        WHERE o.org_id = p.org_id AND o.subject_id = p.id AND o.action = 'planBackupCreate'
          AND o.finished_at IS NULL AND o.phase <> 'Held'
          AND o.created_at > statement_timestamp() - make_interval(secs => sqlc.arg(stall_seconds)::double precision)
    )::boolean AS in_flight,
    statement_timestamp()::timestamptz AS checked_at
FROM backup_policies p
LEFT JOIN LATERAL (
    SELECT max(b.completed_at) AS completed_at FROM backups b
    WHERE (b.org_id, b.installation_id, b.policy_id) = (p.org_id, p.installation_id, p.id)
      AND b.phase IN ('Succeeded', 'Verified')
) last ON true
WHERE p.org_id = sqlc.arg(org_id) AND p.installation_id = sqlc.arg(installation_id) AND p.schedule = 'daily'
  AND (sqlc.narg(policy_id)::uuid IS NULL OR p.id = sqlc.narg(policy_id))
ORDER BY p.id;

-- name: ReadBackupScheduleGenerations :one
SELECT i.trust_generation::bigint AS trust_generation, org.policy_generation::bigint AS policy_generation
FROM organizations org JOIN installations i ON i.id = org.installation_id
WHERE org.id = sqlc.arg(org_id) AND i.id = sqlc.arg(installation_id);

-- name: InsertScheduledBackupOperation :execrows
-- The slot, operation and its authority are one statement because each references the other.
-- A slot that another scheduler already admitted inserts nothing.
WITH slot AS (
    INSERT INTO scheduled_actions (org_id, id, policy_id, due_at, operation_id, trust_generation)
    SELECT p.org_id, sqlc.arg(schedule_id)::uuid, p.subject_id, sqlc.arg(due_at)::timestamptz,
        sqlc.arg(operation_id)::uuid, p.trust_generation
    FROM change_plans p
    WHERE p.org_id = sqlc.arg(org_id) AND p.id = sqlc.arg(plan_id) AND p.actor_kind = 'system'
      AND p.action = 'planBackupCreate' AND p.subject_kind = 'BackupPolicy' AND p.phase = 'Applied'
    ON CONFLICT (org_id, policy_id, due_at) DO NOTHING
    RETURNING org_id, id
), op AS (
    INSERT INTO operations (org_id, id, plan_id, plan_digest, actor_id, subject_kind, subject_id, action,
        scope_kind, authority, authority_ref, schedule_ref, trust_generation, policy_generation)
    SELECT p.org_id, sqlc.arg(operation_id)::uuid, p.id, p.plan_digest, p.actor_id, p.subject_kind, p.subject_id, p.action,
        'organization', 'backup-scheduler', slot.id, slot.id, p.trust_generation, p.base_policy_generation
    FROM change_plans p JOIN slot ON slot.org_id = p.org_id
    WHERE p.org_id = sqlc.arg(org_id) AND p.id = sqlc.arg(plan_id)
    RETURNING org_id, id, subject_id, actor_id, policy_generation, plan_digest, authority
), authority AS (
    INSERT INTO operation_authorizations (org_id, operation_id, policy_generation, subject_id, authorized_by, plan_digest, authority)
    SELECT org_id, id, policy_generation, subject_id, actor_id, plan_digest, authority FROM op
)
INSERT INTO operation_index (id, org_id) SELECT id, org_id FROM op;

-- name: CheckScheduledBackupAuthority :one
-- The approved policy is the authority of a scheduled backup: the slot must still name this
-- operation and the organization policy must be the one it was admitted under.
SELECT CASE
    WHEN org.policy_generation <> o.policy_generation THEN 'policy-changed'
    WHEN NOT EXISTS (
        SELECT FROM scheduled_actions s
        JOIN operation_authorizations a ON (a.org_id, a.operation_id) = (s.org_id, s.operation_id)
        WHERE (s.org_id, s.id) = (o.org_id, o.schedule_ref) AND s.operation_id = o.id
          AND s.policy_id = o.subject_id AND s.trust_generation = o.trust_generation
          AND a.authority = 'backup-scheduler' AND a.plan_digest = o.plan_digest
    ) THEN 'principal-revoked'
    ELSE '' END::text AS blocked
FROM operations o JOIN organizations org ON org.id = o.org_id
WHERE o.org_id = $1 AND o.id = $2 AND o.authority = 'backup-scheduler';
