-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- Preview names use the same global uniqueness boundary as ordinary routes.
-- A reserved name stays attached to one group and PR across generations.
ALTER TABLE host_reservations
    DROP CONSTRAINT host_reservations_reservation_kind_check,
    DROP CONSTRAINT host_reservations_check,
    ADD CONSTRAINT host_reservations_reservation_kind_check
        CHECK (reservation_kind IN ('management', 'reserved', 'route', 'preview')),
    ADD CONSTRAINT host_reservations_check CHECK (
        (reservation_kind = 'route' AND org_id IS NOT NULL AND route_id IS NOT NULL)
        OR (reservation_kind IN ('management', 'reserved') AND org_id IS NULL AND route_id IS NULL)
        OR (reservation_kind = 'preview' AND org_id IS NOT NULL AND route_id IS NULL
            AND host ~ '^pr-[1-9][0-9]{0,9}-[a-z0-9]([a-z0-9-]*[a-z0-9])?-preview[.]')),
    ADD CONSTRAINT preview_name_owner UNIQUE (org_id, host, reservation_kind);

CREATE TABLE preview_access_hosts (
    org_id uuid NOT NULL,
    group_id uuid NOT NULL,
    number integer NOT NULL,
    host fqdn NOT NULL,
    reservation_kind text GENERATED ALWAYS AS ('preview') STORED,
    PRIMARY KEY (org_id, group_id, number),
    UNIQUE (org_id, group_id, number, host),
    UNIQUE (host),
    FOREIGN KEY (org_id, group_id, number) REFERENCES preview_pulls (org_id, group_id, number),
    FOREIGN KEY (org_id, host, reservation_kind) REFERENCES host_reservations (org_id, host, reservation_kind)
);
ALTER TABLE preview_access_hosts ENABLE ROW LEVEL SECURITY;
ALTER TABLE preview_access_hosts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON preview_access_hosts TO codename_api
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
GRANT SELECT, INSERT ON preview_access_hosts TO codename_api;
GRANT SELECT ON preview_access_hosts TO codename_backup;

-- Only durable evidence is kept. The signed exchange secret and session
-- cookies are never persisted by the control plane or its audit records.
CREATE TABLE preview_access_issuances (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    project_id uuid NOT NULL,
    group_id uuid NOT NULL,
    number integer NOT NULL,
    candidate_generation generation_no NOT NULL,
    environment_id uuid NOT NULL,
    head_sha text NOT NULL CHECK (head_sha ~ '^[0-9a-f]{40}([0-9a-f]{24})?$'),
    host fqdn NOT NULL,
    agent_id uuid NOT NULL,
    enrollment_generation generation_no NOT NULL,
    subject_id uuid NOT NULL,
    session_id uuid NOT NULL,
    credential_generation generation_no NOT NULL,
    trust_generation generation_no NOT NULL,
    kind text NOT NULL CHECK (kind IN ('member', 'share')),
    issued_at timestamptz NOT NULL,
    exchange_before timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    request_id uuid NOT NULL,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, group_id, number, candidate_generation)
        REFERENCES preview_instances (org_id, group_id, number, candidate_generation),
    FOREIGN KEY (org_id, environment_id) REFERENCES preview_instances (org_id, environment_id),
    FOREIGN KEY (org_id, group_id, number, host) REFERENCES preview_access_hosts (org_id, group_id, number, host),
    FOREIGN KEY (org_id, project_id) REFERENCES projects (org_id, id),
    FOREIGN KEY (org_id, agent_id) REFERENCES agents (org_id, id),
    FOREIGN KEY (org_id, subject_id) REFERENCES memberships (org_id, user_id),
    FOREIGN KEY (session_id, subject_id) REFERENCES human_sessions (id, user_id),
    CHECK (issued_at < exchange_before AND exchange_before <= expires_at),
    CHECK ((kind = 'member' AND exchange_before <= issued_at + interval '60 seconds'
             AND expires_at <= issued_at + interval '12 hours')
        OR (kind = 'share' AND exchange_before = expires_at AND expires_at <= issued_at + interval '168 hours'))
);
CREATE INDEX preview_access_active ON preview_access_issuances (org_id, group_id, trust_generation, expires_at)
    WHERE revoked_at IS NULL;
CREATE INDEX preview_access_subject ON preview_access_issuances (org_id, subject_id)
    WHERE revoked_at IS NULL;
ALTER TABLE preview_access_issuances ENABLE ROW LEVEL SECURITY;
ALTER TABLE preview_access_issuances FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON preview_access_issuances TO codename_api
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
CREATE POLICY preview_issue_subject ON preview_access_issuances AS RESTRICTIVE FOR INSERT TO codename_api
    WITH CHECK (subject_id = tenant_subject() AND revoked_at IS NULL);
CREATE POLICY preview_revoke_once ON preview_access_issuances AS RESTRICTIVE FOR UPDATE TO codename_api
    USING (revoked_at IS NULL) WITH CHECK (revoked_at IS NOT NULL);
CREATE POLICY preview_approval ON preview_access_issuances FOR SELECT TO codename_signer
    USING (org_id = tenant_org());
GRANT SELECT, INSERT, UPDATE (revoked_at) ON preview_access_issuances TO codename_api;
GRANT SELECT ON preview_access_issuances TO codename_backup;
GRANT SELECT (org_id, id, project_id, group_id, number, candidate_generation, environment_id, head_sha,
              host, agent_id, enrollment_generation, subject_id, session_id, credential_generation,
              trust_generation, kind, issued_at, exchange_before, expires_at, revoked_at)
    ON preview_access_issuances TO codename_signer;

CREATE POLICY preview_access_review ON preview_groups FOR SELECT TO codename_signer
    USING (org_id = tenant_org());
CREATE POLICY preview_access_review ON preview_pulls FOR SELECT TO codename_signer
    USING (org_id = tenant_org());
GRANT SELECT (org_id, id, project_id, application_id, source_id, placement_group_id, enabled, auto_deploy)
    ON preview_groups TO codename_signer;
GRANT SELECT (org_id, group_id, number, phase, head_sha, candidate_generation, expires_at)
    ON preview_pulls TO codename_signer;

-- +goose StatementBegin
CREATE FUNCTION record_preview_revocation() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, codename AS $$
BEGIN
    -- Use the ordinary organization revocation clock, including for bulk
    -- withdrawals caused by changing a member or replacing an environment.
    PERFORM id FROM codename.organizations WHERE id = NEW.org_id FOR UPDATE;
    INSERT INTO codename.revocations
        (org_id, sequence, subject_type, subject_id, trust_generation, proof_digest, occurred_at)
    SELECT NEW.org_id, coalesce(max(sequence), 0) + 1, 'token', NEW.id, NEW.trust_generation,
           sha256(convert_to('preview-access/' || NEW.id::text, 'UTF8')), NEW.revoked_at
    FROM codename.revocations WHERE org_id = NEW.org_id;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER preview_revocation AFTER UPDATE OF revoked_at ON preview_access_issuances
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION record_preview_revocation();

-- +goose StatementBegin
CREATE FUNCTION withdraw_preview_access() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, codename AS $$
BEGIN
    IF TG_TABLE_NAME = 'preview_instances' THEN
        UPDATE codename.preview_access_issuances SET revoked_at = clock_timestamp()
        WHERE org_id = OLD.org_id AND environment_id = OLD.environment_id AND revoked_at IS NULL;
    ELSIF TG_TABLE_NAME = 'preview_groups' THEN
        UPDATE codename.preview_access_issuances SET revoked_at = clock_timestamp()
        WHERE org_id = OLD.org_id AND group_id = OLD.id AND revoked_at IS NULL;
    ELSIF TG_TABLE_NAME = 'project_grants' THEN
        UPDATE codename.preview_access_issuances SET revoked_at = clock_timestamp()
        WHERE org_id = OLD.org_id AND subject_id = OLD.user_id AND project_id = OLD.project_id AND revoked_at IS NULL;
    ELSIF TG_TABLE_NAME = 'memberships' THEN
        UPDATE codename.preview_access_issuances SET revoked_at = clock_timestamp()
        WHERE org_id = OLD.org_id AND subject_id = OLD.user_id AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER withdraw_preview_environment AFTER UPDATE OF revoked_at ON preview_instances
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION withdraw_preview_access();
CREATE TRIGGER withdraw_preview_group AFTER UPDATE OF enabled, auto_deploy ON preview_groups
    FOR EACH ROW WHEN (OLD.enabled AND OLD.auto_deploy AND NOT (NEW.enabled AND NEW.auto_deploy))
    EXECUTE FUNCTION withdraw_preview_access();
-- Recovery already fences the entire trust generation. Do not give that
-- separate role read or write access to interactive preview grants.
CREATE TRIGGER withdraw_preview_project AFTER UPDATE OF revoked_at ON project_grants
    FOR EACH ROW WHEN (current_user = 'codename_api' AND OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION withdraw_preview_access();
CREATE TRIGGER withdraw_preview_member AFTER UPDATE OF revoked_at, role ON memberships
    FOR EACH ROW WHEN (current_user = 'codename_api' AND OLD.revoked_at IS NULL
        AND (NEW.revoked_at IS NOT NULL OR OLD.role <> NEW.role))
    EXECUTE FUNCTION withdraw_preview_access();

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
-- Keep the reserved host and all revocation evidence on an unsafe downgrade.
ALTER TABLE preview_access_hosts ADD CONSTRAINT preview_access_down_empty CHECK (false);
DROP TRIGGER withdraw_preview_member ON memberships;
DROP TRIGGER withdraw_preview_project ON project_grants;
DROP TRIGGER withdraw_preview_group ON preview_groups;
DROP TRIGGER withdraw_preview_environment ON preview_instances;
DROP FUNCTION withdraw_preview_access();
DROP TRIGGER preview_revocation ON preview_access_issuances;
DROP FUNCTION record_preview_revocation();
REVOKE SELECT (org_id, group_id, number, phase, head_sha, candidate_generation, expires_at)
    ON preview_pulls FROM codename_signer;
REVOKE SELECT (org_id, id, project_id, application_id, source_id, placement_group_id, enabled, auto_deploy)
    ON preview_groups FROM codename_signer;
DROP POLICY preview_access_review ON preview_pulls;
DROP POLICY preview_access_review ON preview_groups;
DROP TABLE preview_access_issuances;
DROP TABLE preview_access_hosts;
ALTER TABLE host_reservations
    DROP CONSTRAINT preview_name_owner,
    DROP CONSTRAINT host_reservations_reservation_kind_check,
    DROP CONSTRAINT host_reservations_check,
    ADD CONSTRAINT host_reservations_reservation_kind_check
        CHECK (reservation_kind IN ('management', 'reserved', 'route')),
    ADD CONSTRAINT host_reservations_check CHECK (
        (reservation_kind = 'route' AND org_id IS NOT NULL AND route_id IS NOT NULL)
        OR (reservation_kind <> 'route' AND org_id IS NULL AND route_id IS NULL));
