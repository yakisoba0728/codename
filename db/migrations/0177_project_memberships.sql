-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- Existing administrators keep their role. No role upgrade or reactivation
-- is granted to the API. Revoked membership keys remain checkpoint evidence.
ALTER TABLE memberships DROP CONSTRAINT memberships_role_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_role_check CHECK (role IN ('admin','member'));

CREATE TABLE member_invitations (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    user_id uuid NOT NULL REFERENCES users (id),
    project_id uuid NOT NULL,
    issuer_id uuid NOT NULL,
    role text NOT NULL DEFAULT 'member' CHECK (role = 'member'),
    access text NOT NULL DEFAULT 'read' CHECK (access = 'read'),
    token_mac sha256_digest NOT NULL,
    trust_generation generation_no NOT NULL,
    policy_generation generation_no NOT NULL,
    project_generation generation_no NOT NULL,
    user_generation generation_no NOT NULL,
    issuer_generation generation_no NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    accepted_at timestamptz,
    revoked_at timestamptz,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, project_id) REFERENCES projects (org_id, id),
    FOREIGN KEY (org_id, issuer_id) REFERENCES memberships (org_id, user_id),
    CHECK (user_id <> issuer_id),
    CHECK (expires_at > created_at AND expires_at <= created_at + interval '10 minutes'),
    CHECK (accepted_at IS NULL OR (accepted_at >= created_at AND accepted_at < expires_at AND revoked_at IS NULL)),
    CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);
CREATE UNIQUE INDEX member_invitation_pending ON member_invitations (org_id, user_id)
    WHERE accepted_at IS NULL AND revoked_at IS NULL;
ALTER TABLE member_invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE member_invitations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON member_invitations TO codename_api
    USING (org_id = codename.tenant_org()) WITH CHECK (org_id = codename.tenant_org());
CREATE POLICY member_invitation_read ON member_invitations AS RESTRICTIVE FOR SELECT TO codename_api
    USING (user_id=codename.tenant_subject() OR EXISTS (
        SELECT FROM memberships m WHERE (m.org_id,m.user_id)=(member_invitations.org_id,codename.tenant_subject())
            AND m.role='admin' AND m.revoked_at IS NULL));
CREATE POLICY member_invitation_issue ON member_invitations AS RESTRICTIVE FOR INSERT TO codename_api
    WITH CHECK (issuer_id = codename.tenant_subject() AND accepted_at IS NULL AND revoked_at IS NULL
        AND EXISTS (SELECT FROM memberships m WHERE (m.org_id,m.user_id) = (member_invitations.org_id,member_invitations.issuer_id)
                    AND m.role='admin' AND m.revoked_at IS NULL));
CREATE POLICY member_invitation_consume ON member_invitations AS RESTRICTIVE FOR UPDATE TO codename_api
    USING (accepted_at IS NULL AND revoked_at IS NULL)
    WITH CHECK ((accepted_at IS NOT NULL AND user_id=codename.tenant_subject() AND expires_at > clock_timestamp())
        OR (revoked_at IS NOT NULL AND EXISTS (
            SELECT FROM memberships m WHERE (m.org_id,m.user_id)=(member_invitations.org_id,codename.tenant_subject())
                AND m.role='admin' AND m.revoked_at IS NULL)));
GRANT SELECT, INSERT, UPDATE (accepted_at, revoked_at) ON member_invitations TO codename_api;
GRANT SELECT ON member_invitations TO codename_backup;
CREATE POLICY member_accept ON memberships AS RESTRICTIVE FOR INSERT TO codename_api
    WITH CHECK (role='admin' OR (user_id=codename.tenant_subject() AND EXISTS (
        SELECT FROM member_invitations invitation
        WHERE (invitation.org_id,invitation.user_id)=(memberships.org_id,memberships.user_id)
            AND invitation.accepted_at IS NOT NULL AND invitation.revoked_at IS NULL)));

-- Bind project access to an accepted, account-specific invitation. Neither
-- an extra project nor a deploy/manage grant can be supplied in the request.
GRANT INSERT (org_id,project_id,user_id,access), UPDATE (revoked_at) ON project_grants TO codename_api;
CREATE POLICY project_member_accept ON project_grants AS RESTRICTIVE FOR INSERT TO codename_api
    WITH CHECK (access='read' AND user_id=codename.tenant_subject() AND EXISTS (
        SELECT FROM member_invitations invitation
        WHERE (invitation.org_id,invitation.user_id,invitation.project_id) =
              (project_grants.org_id,project_grants.user_id,project_grants.project_id)
          AND invitation.accepted_at IS NOT NULL AND invitation.revoked_at IS NULL));
CREATE POLICY project_member_revoke ON project_grants AS RESTRICTIVE FOR UPDATE TO codename_api
    USING (revoked_at IS NULL AND EXISTS (
        SELECT FROM memberships m WHERE (m.org_id,m.user_id)=(project_grants.org_id,codename.tenant_subject())
          AND m.role='admin' AND m.revoked_at IS NULL))
    WITH CHECK (revoked_at IS NOT NULL);

-- Recovery has access to identifiers and revocation stamps only. Apply
-- the role predicate inside RLS when validating an administrator's session,
-- leaving all memberships visible for the separate checkpoint replay.
CREATE POLICY recovery_administrator_session ON memberships AS RESTRICTIVE FOR SELECT TO codename_recovery
    USING (current_setting('app.recovery_admin_only',true) IS DISTINCT FROM 'on' OR role='admin');

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;

-- Never discard a membership, invitation or its revocation on downgrade.
ALTER TABLE member_invitations ADD CONSTRAINT membership_evidence_must_be_preserved CHECK (false);
ALTER TABLE memberships DROP CONSTRAINT memberships_role_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_role_check CHECK (role IN ('admin'));
DROP POLICY recovery_administrator_session ON memberships;
DROP POLICY member_accept ON memberships;
DROP POLICY project_member_revoke ON project_grants;
DROP POLICY project_member_accept ON project_grants;
REVOKE INSERT (org_id,project_id,user_id,access), UPDATE (revoked_at) ON project_grants FROM codename_api;
DROP TABLE member_invitations;
