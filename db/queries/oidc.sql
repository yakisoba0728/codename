-- name: LockOIDCPolicy :one
SELECT i.login_generation::bigint AS generation, i.access_profile, i.management_origin,
    coalesce(o.issuer,'')::text AS issuer, coalesce(o.client_id,'')::text AS client_id,
    o.client_secret_ciphertext, o.emergency_admin, coalesce(o.password_disabled,false)::boolean AS password_disabled,
    ((o.login_generation = i.login_generation AND o.trust_generation = i.trust_generation
     AND o.management_generation = i.management_generation AND NOT i.restore_locked AND NOT i.upgrade_failed_locked
     AND i.issuance_lock_reason IS DISTINCT FROM 'cp-history-regressed' AND
     NOT EXISTS (SELECT FROM recovery_states WHERE stage <> 'unlocked')) IS TRUE)::boolean AS current_policy
FROM installations i LEFT JOIN oidc_settings o ON o.installation_id=i.id
WHERE i.id = $1 FOR SHARE OF i;

-- name: LockOIDCChange :exec
SELECT id FROM installations WHERE id = $1 FOR UPDATE;

-- name: AdvanceLoginGeneration :execrows
UPDATE installations SET login_generation = login_generation + 1
WHERE id = $1 AND login_generation = sqlc.arg(generation)::bigint;

-- name: DeleteOIDCSettings :exec
DELETE FROM oidc_settings WHERE installation_id = $1;

-- name: InsertOIDCSettings :execrows
INSERT INTO oidc_settings (installation_id, issuer, client_id, client_secret_ciphertext,
    emergency_admin, password_disabled, management_generation, trust_generation, login_generation)
SELECT i.id, sqlc.arg(issuer), sqlc.arg(client_id), sqlc.narg(client_secret_ciphertext),
    sqlc.arg(emergency_admin), sqlc.arg(password_disabled), i.management_generation, i.trust_generation, i.login_generation
FROM installations i WHERE i.id = sqlc.arg(installation_id);

-- name: InsertOIDCLink :exec
INSERT INTO oidc_links (installation_id, id, user_id, subject_mac, linked) VALUES ($1,$2,$3,$4,$5);

-- name: ListOIDCLinks :many
SELECT id, user_id, subject_mac::bytea, linked FROM oidc_links WHERE installation_id = $1 ORDER BY id;

-- name: OIDCLinkBySubject :one
SELECT id, user_id, linked FROM oidc_links WHERE installation_id = $1 AND subject_mac = $2;

-- name: LockOIDCLink :one
SELECT id, linked FROM oidc_links WHERE installation_id = $1 AND user_id = $2 FOR UPDATE;

-- name: ConfirmOIDCLink :execrows
UPDATE oidc_links SET linked = true WHERE installation_id = $1 AND id = $2 AND NOT linked;

-- name: InsertOIDCState :exec
INSERT INTO oidc_pending (installation_id, state_mac, browser_mac, expires_at) VALUES ($1,$2,$3,$4);

-- name: PruneOIDCStates :exec
DELETE FROM oidc_pending WHERE installation_id = $1 AND expires_at <= sqlc.arg(at);

-- name: TakeOIDCState :one
DELETE FROM oidc_pending WHERE installation_id = $1 AND state_mac = $2 AND browser_mac = $3
    AND expires_at > sqlc.arg(at) RETURNING expires_at;

-- name: InsertEmergencyNotice :exec
INSERT INTO oidc_emergency_notices (installation_id, id, user_id) VALUES ($1,$2,$3);

-- name: LatestEmergencyNotice :one
SELECT occurred_at FROM oidc_emergency_notices WHERE installation_id = $1 ORDER BY occurred_at DESC LIMIT 1;
