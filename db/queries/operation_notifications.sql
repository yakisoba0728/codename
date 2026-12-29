-- name: LockOperationNotification :one
-- The job carries only a reference. Re-read the committed operation, channel
-- and purpose-bound credential on every attempt, including after rescue.
SELECT o.id AS operation_id, o.project_id, o.environment_id, o.action, o.phase,
       b.created_at AS occurred_at, (b.payload->>'type')::text AS event_type,
       md5(o.org_id::text || '/' || o.id::text || '/' ||
           regexp_replace(b.payload->>'type', '^example[.]codename[.](operation[.])?', '') ||
           CASE WHEN b.payload->>'type' LIKE '%.held' THEN '/' || (b.payload->>'incident') ELSE '' END)::uuid AS event_id,
       c.id AS channel_id, c.generation::bigint AS channel_generation, i.trust_generation::bigint AS trust_generation,
       c.endpoint, c.event_types, c.credential_version_id, r.id AS secret_id,
       sp.key_id, sp.ciphertext,
       (c.enabled AND c.generation::text=b.payload->>'generation'
         AND (b.payload->>'type' NOT LIKE '%.held' OR
            coalesce(b.payload->>'incident', '') ~ '^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$')
         AND i.trust_generation=b.trust_generation AND o.trust_generation=b.trust_generation
         AND (c.credential_version_id IS NULL OR (r.id IS NOT NULL AND sp.version_id IS NOT NULL)))::boolean AS active,
       (i.restore_locked OR i.upgrade_failed_locked OR i.issuance_lock_reason IS NOT DISTINCT FROM 'cp-history-regressed'
          OR EXISTS (SELECT FROM recovery_states rs WHERE rs.installation_id=i.id AND rs.stage<>'unlocked'))::boolean AS locked
FROM outbox b
JOIN operations o ON (o.org_id,o.id)=(b.org_id,b.operation_id)
JOIN organizations z ON z.id=b.org_id
JOIN installations i ON i.id=z.installation_id
JOIN notification_channels c ON c.org_id=b.org_id AND c.id::text=b.payload->>'channel'
LEFT JOIN secret_versions v ON (v.org_id,v.id)=(c.org_id,c.credential_version_id)
    AND v.purpose='notification' AND v.revoked_at IS NULL
LEFT JOIN secret_refs r ON (r.org_id,r.id)=(v.org_id,v.secret_id) AND r.archived_at IS NULL AND NOT r.needs_review
    AND r.project_id IS NULL AND r.environment_id IS NULL
LEFT JOIN secret_payloads sp ON (sp.org_id,sp.version_id,sp.purpose)=(v.org_id,v.id,v.purpose)
WHERE b.org_id=sqlc.arg(org_id) AND b.id=sqlc.arg(outbox_id)
  AND i.id=sqlc.arg(installation_id) AND b.event_kind='operation.notification' AND b.published_at IS NOT NULL
FOR UPDATE OF b;

-- name: LastOperationNotification :one
SELECT id, attempt, outcome, retry_at, clock_timestamp()::timestamptz AS db_now
FROM notification_deliveries
WHERE org_id=$1 AND channel_id=$2 AND event_id=$3 AND test_operation_id IS NULL
ORDER BY attempt DESC LIMIT 1 FOR UPDATE;

-- name: RecordNotificationEvent :exec
INSERT INTO domain_events (org_id,id,project_id,environment_id,event_type,source,occurred_at,payload)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (org_id,id) DO NOTHING;

-- name: ClaimOperationNotification :one
INSERT INTO notification_deliveries (org_id,id,channel_id,event_id,attempt,outcome,created_at,retry_at,channel_generation,trust_generation)
VALUES (sqlc.arg(org_id),gen_random_uuid(),sqlc.arg(channel_id),sqlc.arg(event_id),sqlc.arg(attempt),
    'pending',clock_timestamp(),clock_timestamp()+interval '30 seconds',
    sqlc.arg(channel_generation)::bigint,sqlc.arg(trust_generation)::bigint)
ON CONFLICT DO NOTHING RETURNING id, retry_at;

-- name: ExpireOperationNotification :execrows
UPDATE notification_deliveries SET outcome='failed',retry_at=NULL,failure_code='lease-expired'
WHERE org_id=$1 AND id=$2 AND event_id IS NOT NULL AND outcome='pending' AND retry_at<=clock_timestamp();

-- name: FinishOperationNotification :execrows
UPDATE notification_deliveries
SET outcome=sqlc.arg(outcome), failure_code=nullif(sqlc.arg(failure_code)::text,''),
    retry_at=CASE WHEN sqlc.arg(delay_seconds)::integer > 0
    THEN clock_timestamp()+make_interval(secs => sqlc.arg(delay_seconds)::integer) END
WHERE org_id=sqlc.arg(org_id) AND id=sqlc.arg(id) AND event_id IS NOT NULL
  AND outcome='pending' AND retry_at>clock_timestamp();
