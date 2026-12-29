-- The admin-only queries used for plans, credentials, audit and recovery
-- deliberately do not include read grants.
-- name: ListReaderOrganizations :many
SELECT org_id FROM memberships
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL AND role = 'member'
ORDER BY org_id;

-- name: CheckMemberSession :one
SELECT EXISTS (
    SELECT FROM human_sessions h JOIN users u ON u.id=h.user_id
    JOIN installations i ON i.id=u.installation_id
    JOIN organizations o ON o.installation_id=i.id
    WHERE i.id=sqlc.arg(installation_id) AND o.id=sqlc.arg(org_id)
      AND h.user_id=sqlc.arg(user_id) AND h.id=sqlc.arg(session_id)
      AND u.disabled_at IS NULL AND u.credential_generation=h.credential_generation
      AND h.revoked_at IS NULL AND h.trust_generation=i.trust_generation
      AND h.expires_at > clock_timestamp() AND h.last_seen_at > clock_timestamp() - interval '30 minutes'
      AND i.bootstrapped_at IS NOT NULL AND NOT i.restore_locked AND NOT i.upgrade_failed_locked
      AND i.issuance_lock_reason IS DISTINCT FROM 'cp-history-regressed'
      AND NOT EXISTS (SELECT FROM recovery_states WHERE stage<>'unlocked')
);

-- name: ActiveReaderProjects :many
SELECT g.project_id FROM memberships m
JOIN project_grants g USING (org_id,user_id)
WHERE m.org_id=sqlc.arg(org_id) AND m.user_id=sqlc.arg(user_id) AND m.role='member'
  AND m.revoked_at IS NULL AND g.revoked_at IS NULL AND g.access='read'
ORDER BY g.project_id LIMIT 2;

-- name: IsInvitationRecipient :one
SELECT EXISTS (
    SELECT FROM member_invitations v
    JOIN organizations o ON o.id=v.org_id
    JOIN installations i ON i.id=o.installation_id
    WHERE v.org_id=sqlc.arg(org_id) AND v.user_id=sqlc.arg(user_id)
      AND (sqlc.narg(invitation_id)::uuid IS NULL OR v.id=sqlc.narg(invitation_id))
      AND v.accepted_at IS NULL AND v.revoked_at IS NULL AND v.expires_at>clock_timestamp()
      AND v.trust_generation=i.trust_generation AND NOT i.issuance_locked
      AND v.policy_generation=o.policy_generation
      AND NOT EXISTS (SELECT FROM memberships m WHERE (m.org_id,m.user_id)=(v.org_id,v.user_id))
);

-- name: ListOrganizationMembers :many
SELECT m.user_id,m.role,m.revoked_at,g.project_id FROM memberships m
LEFT JOIN project_grants g ON (g.org_id,g.user_id)=(m.org_id,m.user_id) AND g.access='read' AND m.role='member'
WHERE m.org_id=sqlc.arg(org_id)
  AND (sqlc.narg(after_id)::uuid IS NULL OR m.user_id > sqlc.narg(after_id))
ORDER BY m.user_id LIMIT sqlc.arg(page_limit);

-- name: ListMemberInvitations :many
SELECT id,user_id,project_id,created_at,expires_at,
    (CASE WHEN accepted_at IS NOT NULL THEN 'Accepted'
          WHEN revoked_at IS NOT NULL AND revoked_at<expires_at THEN 'Revoked'
          WHEN expires_at<=clock_timestamp() THEN 'Expired'
          ELSE 'Pending' END)::text AS phase
FROM member_invitations
WHERE org_id=sqlc.arg(org_id)
  AND (sqlc.narg(after_id)::uuid IS NULL OR id>sqlc.narg(after_id))
ORDER BY id LIMIT sqlc.arg(page_limit);

-- name: LockMembershipBoundary :one
SELECT i.trust_generation::bigint, o.policy_generation::bigint, i.issuance_locked
FROM installations i JOIN organizations o ON o.installation_id=i.id
WHERE i.id=sqlc.arg(installation_id) AND o.id=sqlc.arg(org_id) AND i.bootstrapped_at IS NOT NULL
  AND NOT i.restore_locked AND NOT i.upgrade_failed_locked
  AND i.issuance_lock_reason IS DISTINCT FROM 'cp-history-regressed'
  AND NOT EXISTS (SELECT FROM recovery_states WHERE stage<>'unlocked')
FOR SHARE OF i,o;

-- name: InvitationProjectGeneration :one
SELECT generation::bigint FROM projects WHERE org_id=$1 AND id=$2;

-- name: LockMemberUser :one
SELECT credential_generation::bigint FROM users WHERE installation_id=$1 AND id=$2
  AND disabled_at IS NULL AND octet_length(mfa_ciphertext)>0 FOR NO KEY UPDATE;

-- name: MembershipKeyExists :one
SELECT EXISTS(SELECT FROM memberships WHERE org_id=$1 AND user_id=$2);

-- name: ExpireMemberInvitations :exec
UPDATE member_invitations SET revoked_at=clock_timestamp()
WHERE org_id=$1 AND user_id=$2 AND revoked_at IS NULL AND accepted_at IS NULL AND expires_at<=clock_timestamp();

-- name: InsertMemberInvitation :one
WITH stamp AS (SELECT clock_timestamp() AS at)
INSERT INTO member_invitations (org_id,id,user_id,project_id,issuer_id,token_mac,
    trust_generation,policy_generation,project_generation,user_generation,issuer_generation,created_at,expires_at)
SELECT sqlc.arg(org_id)::uuid,sqlc.arg(id)::uuid,sqlc.arg(user_id)::uuid,sqlc.arg(project_id)::uuid,sqlc.arg(issuer_id)::uuid,sqlc.arg(token_mac)::bytea,
    sqlc.arg(trust_generation)::bigint,sqlc.arg(policy_generation)::bigint,
    sqlc.arg(project_generation)::bigint,sqlc.arg(user_generation)::bigint,sqlc.arg(issuer_generation)::bigint,
    stamp.at,stamp.at+interval '10 minutes' FROM stamp
ON CONFLICT DO NOTHING RETURNING created_at,expires_at;

-- name: LockPendingMemberInvitation :one
SELECT user_id,project_id,issuer_id,token_mac::bytea,trust_generation::bigint,policy_generation::bigint,
       project_generation::bigint,user_generation::bigint,issuer_generation::bigint
FROM member_invitations
WHERE org_id=$1 AND id=$2 AND user_id=$3 AND project_id=$4
  AND revoked_at IS NULL AND accepted_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE;

-- name: AcceptMemberInvitation :execrows
UPDATE member_invitations SET accepted_at=clock_timestamp()
WHERE org_id=$1 AND id=$2 AND user_id=$3 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at>clock_timestamp();

-- name: InsertProjectMember :execrows
INSERT INTO memberships (org_id,user_id,role) VALUES ($1,$2,'member') ON CONFLICT DO NOTHING;

-- name: InsertMemberReadGrant :execrows
INSERT INTO project_grants (org_id,user_id,project_id,access) VALUES ($1,$2,$3,'read') ON CONFLICT DO NOTHING;

-- name: RevokeMemberInvitation :one
UPDATE member_invitations SET revoked_at=clock_timestamp()
WHERE org_id=$1 AND id=$2 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at>clock_timestamp()
RETURNING user_id,project_id,created_at,expires_at;

-- name: RevokeMemberReadGrant :execrows
UPDATE project_grants SET revoked_at=clock_timestamp()
WHERE org_id=$1 AND user_id=$2 AND project_id=$3 AND access='read' AND revoked_at IS NULL;

-- name: RevokeProjectMember :one
UPDATE memberships SET revoked_at=clock_timestamp()
WHERE org_id=$1 AND user_id=$2 AND role='member' AND revoked_at IS NULL RETURNING revoked_at;

-- name: EndMemberSessions :exec
UPDATE human_sessions SET revoked_at=clock_timestamp() WHERE user_id=$1 AND revoked_at IS NULL;

-- name: RevokeMemberTokens :exec
UPDATE api_tokens SET revoked_at=clock_timestamp() WHERE org_id=$1 AND issued_by=$2 AND revoked_at IS NULL;

-- name: ReadRevokedProjectMember :one
SELECT g.project_id,m.revoked_at FROM memberships m JOIN project_grants g USING (org_id,user_id)
WHERE m.org_id=sqlc.arg(org_id) AND m.user_id=sqlc.arg(user_id) AND m.role='member'
  AND m.revoked_at IS NOT NULL AND g.revoked_at IS NOT NULL AND g.access='read';

-- name: ReadRevokedMemberInvitation :one
SELECT user_id,project_id,created_at,expires_at FROM member_invitations
WHERE org_id=$1 AND id=$2 AND accepted_at IS NULL AND revoked_at IS NOT NULL AND revoked_at<expires_at;
