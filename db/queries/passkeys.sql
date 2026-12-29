-- name: PasskeyAdministrator :one
SELECT i.management_origin
FROM installations i
JOIN installation_owners o ON o.installation_id = i.id
JOIN memberships m ON m.org_id = o.org_id
WHERE i.id = sqlc.arg(installation_id) AND m.user_id = sqlc.arg(user_id)
  AND m.role = 'admin' AND m.revoked_at IS NULL
  AND NOT i.restore_locked AND NOT i.upgrade_failed_locked
  AND i.issuance_lock_reason IS DISTINCT FROM 'cp-history-regressed'
  AND NOT EXISTS (SELECT FROM recovery_states WHERE stage <> 'unlocked')
FOR SHARE OF i, m;

-- name: ActivePasskeys :many
SELECT p.id, p.label, p.credential, p.created_at, p.last_used_at
FROM administrator_passkeys p JOIN users u ON u.id = p.user_id
JOIN installations i ON i.id = u.installation_id
WHERE i.id = sqlc.arg(installation_id) AND p.user_id = sqlc.arg(user_id)
  AND p.revoked_at IS NULL AND u.disabled_at IS NULL
  AND p.credential_generation = u.credential_generation
  AND p.trust_generation = i.trust_generation AND p.management_generation = i.management_generation
ORDER BY p.created_at, p.id LIMIT 9 FOR UPDATE OF p;

-- name: AdvancePasskeys :execrows
UPDATE administrator_passkeys p
SET credential_generation = sqlc.arg(next_generation),
    revoked_at = CASE WHEN p.id = sqlc.arg(revoke_id)::uuid THEN now() ELSE NULL END
FROM users u JOIN installations i ON i.id = u.installation_id
WHERE p.user_id = u.id AND i.id = sqlc.arg(installation_id) AND p.user_id = sqlc.arg(user_id)
  AND p.revoked_at IS NULL AND u.disabled_at IS NULL
  AND p.credential_generation = u.credential_generation
  AND p.trust_generation = i.trust_generation AND p.management_generation = i.management_generation;

-- name: InsertPasskey :execrows
INSERT INTO administrator_passkeys
(id, user_id, label, credential_hash, credential, management_generation, trust_generation, credential_generation)
SELECT sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(label), sqlc.arg(credential_hash),
       sqlc.arg(credential), i.management_generation, i.trust_generation, sqlc.arg(next_generation)
FROM installations i WHERE i.id = sqlc.arg(installation_id)
ON CONFLICT (credential_hash) DO NOTHING;

-- name: UsePasskey :execrows
UPDATE administrator_passkeys SET credential = $3, last_used_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: CompletePasskeyRegistration :execrows
UPDATE step_up_challenges SET webauthn_session = NULL, challenge_expires_at = now()
WHERE id = $1 AND session_id = $2 AND verified_at IS NULL AND webauthn_session IS NOT NULL;
