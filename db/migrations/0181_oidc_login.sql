-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- Settings changes invalidate both transports and outstanding MFA challenges
-- without rotating PATs, TOTP or registered WebAuthn credentials.
ALTER TABLE installations ADD COLUMN login_generation generation_no NOT NULL DEFAULT 1;
ALTER TABLE human_sessions ADD COLUMN login_generation generation_no NOT NULL DEFAULT 1;
ALTER TABLE mfa_challenges ADD COLUMN login_generation generation_no NOT NULL DEFAULT 1;
GRANT UPDATE (login_generation) ON installations TO codename_api;

-- +goose StatementBegin
CREATE FUNCTION advance_login_generation() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    NEW.login_generation := OLD.login_generation + 1;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION advance_login_generation() FROM PUBLIC;
CREATE TRIGGER login_settings_changed BEFORE UPDATE OF login_generation ON installations
    FOR EACH ROW EXECUTE FUNCTION advance_login_generation();

-- The worker, signer and recovery paths also recheck human authority directly.
-- Keep stale sessions invisible to every reader, including pre-existing SQL.
CREATE POLICY current_login ON human_sessions AS RESTRICTIVE FOR SELECT
    TO codename_api, codename_worker, codename_signer, codename_recovery
    USING (login_generation = (SELECT i.login_generation FROM installations i WHERE i.id = codename.local_installation()));

CREATE TABLE oidc_settings (
    installation_id uuid PRIMARY KEY REFERENCES installations (id),
    issuer text NOT NULL CHECK (length(issuer) BETWEEN 9 AND 1024 AND issuer LIKE 'https://%'),
    client_id text NOT NULL CHECK (length(client_id) BETWEEN 1 AND 255),
    client_secret_ciphertext bytea CHECK (octet_length(client_secret_ciphertext) BETWEEN 29 AND 1052),
    emergency_admin uuid NOT NULL REFERENCES users (id),
    password_disabled boolean NOT NULL,
    management_generation generation_no NOT NULL,
    trust_generation generation_no NOT NULL,
    login_generation generation_no NOT NULL
);
CREATE TABLE oidc_links (
    installation_id uuid NOT NULL REFERENCES oidc_settings (installation_id) ON DELETE CASCADE,
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id),
    subject_mac sha256_digest NOT NULL,
    linked boolean NOT NULL DEFAULT false,
    UNIQUE (installation_id, user_id),
    UNIQUE (installation_id, subject_mac)
);
CREATE TABLE oidc_pending (
    installation_id uuid NOT NULL REFERENCES oidc_settings (installation_id) ON DELETE CASCADE,
    state_mac sha256_digest PRIMARY KEY,
    browser_mac sha256_digest NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX oidc_pending_expiry ON oidc_pending (installation_id, expires_at);
CREATE TABLE oidc_emergency_notices (
    installation_id uuid NOT NULL REFERENCES installations (id),
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX oidc_latest_notice ON oidc_emergency_notices (installation_id, occurred_at DESC);

ALTER TABLE oidc_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE oidc_settings FORCE ROW LEVEL SECURITY;
ALTER TABLE oidc_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE oidc_links FORCE ROW LEVEL SECURITY;
ALTER TABLE oidc_pending ENABLE ROW LEVEL SECURITY;
ALTER TABLE oidc_pending FORCE ROW LEVEL SECURITY;
ALTER TABLE oidc_emergency_notices ENABLE ROW LEVEL SECURITY;
ALTER TABLE oidc_emergency_notices FORCE ROW LEVEL SECURITY;

CREATE POLICY local_scope ON oidc_settings TO codename_api
    USING (installation_id = codename.local_installation()) WITH CHECK (installation_id = codename.local_installation());
CREATE POLICY local_scope ON oidc_links TO codename_api
    USING (installation_id = codename.local_installation()) WITH CHECK (installation_id = codename.local_installation());
CREATE POLICY local_scope ON oidc_pending TO codename_api
    USING (installation_id = codename.local_installation()) WITH CHECK (installation_id = codename.local_installation());
CREATE POLICY local_scope ON oidc_emergency_notices TO codename_api
    USING (installation_id = codename.local_installation()) WITH CHECK (installation_id = codename.local_installation());
GRANT SELECT, INSERT, DELETE ON oidc_settings, oidc_pending TO codename_api;
GRANT SELECT, INSERT, UPDATE (linked) ON oidc_links TO codename_api;
GRANT SELECT, INSERT ON oidc_emergency_notices TO codename_api;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;

-- A downgrade must not resurrect old login challenges or sessions, or keep
-- an OIDC session alive after its authentication policy has disappeared.
DROP POLICY current_login ON human_sessions;
CREATE POLICY oidc_rollback ON installations FOR SELECT TO codename_migrator USING (true);
CREATE POLICY oidc_rollback ON human_sessions TO codename_migrator
    USING (true) WITH CHECK (revoked_at IS NOT NULL);
CREATE POLICY oidc_rollback ON mfa_challenges TO codename_migrator
    USING (true) WITH CHECK (expires_at = '-infinity');
UPDATE human_sessions SET revoked_at = now() WHERE revoked_at IS NULL AND
    EXISTS (SELECT FROM installations WHERE login_generation > 1);
UPDATE mfa_challenges c SET expires_at = '-infinity' FROM installations i
    WHERE c.installation_id = i.id AND i.login_generation > 1;
DROP POLICY oidc_rollback ON mfa_challenges;
DROP POLICY oidc_rollback ON human_sessions;
DROP POLICY oidc_rollback ON installations;

DROP TABLE oidc_pending, oidc_links, oidc_emergency_notices, oidc_settings;
DROP TRIGGER login_settings_changed ON installations;
DROP FUNCTION advance_login_generation();
ALTER TABLE mfa_challenges DROP COLUMN login_generation;
ALTER TABLE human_sessions DROP COLUMN login_generation;
ALTER TABLE installations DROP COLUMN login_generation;
