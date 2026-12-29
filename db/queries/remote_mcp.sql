-- name: ReadRemoteAIGrant :one
SELECT t.org_id, t.id, t.project_id, t.environment_id, t.application_id, t.issued_by, t.kind, t.scope_names,
       coalesce(t.max_risk::text, '')::text AS max_risk, t.toolsets, t.ip_allowlist,
       t.credential_generation::bigint, t.trust_generation::bigint, t.expires_at, t.revoked_at
FROM api_tokens t
WHERE t.org_id = $1 AND t.id = $2 AND t.issued_by = $3 AND t.kind = 'ai';
