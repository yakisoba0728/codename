-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- An A -> B -> A origin move must not re-enable old sessions or passkeys.
-- Existing installations, challenges and sessions start in the same epoch.
ALTER TABLE installations ADD COLUMN management_generation generation_no NOT NULL DEFAULT 1;
ALTER TABLE human_sessions ADD COLUMN management_generation generation_no NOT NULL DEFAULT 1;
ALTER TABLE mfa_challenges ADD COLUMN management_generation generation_no NOT NULL DEFAULT 1;

-- +goose StatementBegin
CREATE FUNCTION advance_management_generation() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    NEW.management_generation := OLD.management_generation + 1;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION advance_management_generation() FROM PUBLIC;
CREATE TRIGGER management_origin_changed BEFORE UPDATE OF management_origin ON installations
    FOR EACH ROW WHEN (NEW.management_origin IS DISTINCT FROM OLD.management_origin)
    EXECUTE FUNCTION advance_management_generation();

-- NULL means the original TOTP flow. Only a pending ceremony retains WebAuthn
-- session data. It is scoped by the existing step_up_challenges session RLS.
ALTER TABLE step_up_challenges ADD COLUMN webauthn_session bytea
    CHECK (webauthn_session IS NULL OR (verified_at IS NULL AND octet_length(webauthn_session) BETWEEN 1 AND 24576));

CREATE TABLE administrator_passkeys (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id),
    label text NOT NULL CHECK (length(label) BETWEEN 1 AND 64),
    credential_hash sha256_digest NOT NULL UNIQUE,
    credential bytea NOT NULL CHECK (octet_length(credential) BETWEEN 1 AND 8192),
    management_generation generation_no NOT NULL,
    trust_generation generation_no NOT NULL,
    credential_generation generation_no NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at timestamptz
);
CREATE INDEX administrator_passkeys_by_user ON administrator_passkeys
    (user_id, credential_generation, created_at, id) WHERE revoked_at IS NULL;
ALTER TABLE administrator_passkeys ENABLE ROW LEVEL SECURITY;
ALTER TABLE administrator_passkeys FORCE ROW LEVEL SECURITY;
CREATE POLICY own_passkeys ON administrator_passkeys TO codename_api
    USING (user_id = codename.tenant_subject()) WITH CHECK (user_id = codename.tenant_subject());
GRANT SELECT, INSERT, UPDATE (credential, credential_generation, last_used_at, revoked_at)
    ON administrator_passkeys TO codename_api;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;

-- Translate the epoch checks to the older schema before removing them.
-- The tables FORCE RLS even for their owner. These policies exist only
-- inside the migration transaction, never for a running application.
CREATE POLICY passkey_rollback ON installations FOR SELECT TO codename_migrator USING (true);
CREATE POLICY passkey_rollback ON users FOR SELECT TO codename_migrator USING (true);
CREATE POLICY passkey_rollback ON administrator_passkeys FOR SELECT TO codename_migrator USING (true);
CREATE POLICY passkey_rollback ON human_sessions TO codename_migrator
    USING (true) WITH CHECK (revoked_at IS NOT NULL);
CREATE POLICY passkey_rollback ON mfa_challenges TO codename_migrator
    USING (true) WITH CHECK (expires_at = '-infinity');
CREATE POLICY passkey_rollback ON step_up_challenges TO codename_migrator
    USING (webauthn_session IS NOT NULL) WITH CHECK (challenge_expires_at = '-infinity');
UPDATE human_sessions s SET revoked_at = now()
FROM users u JOIN installations i ON i.id = u.installation_id
WHERE s.user_id = u.id AND s.revoked_at IS NULL AND (
    s.management_generation <> i.management_generation OR EXISTS (
        SELECT FROM administrator_passkeys p WHERE p.user_id = u.id AND p.revoked_at IS NULL
          AND p.management_generation = i.management_generation AND p.trust_generation = i.trust_generation
          AND p.credential_generation = u.credential_generation
    )
);
UPDATE mfa_challenges c SET expires_at = '-infinity'
FROM installations i WHERE c.installation_id = i.id AND c.management_generation <> i.management_generation;
UPDATE step_up_challenges SET challenge_expires_at = '-infinity' WHERE webauthn_session IS NOT NULL;
DROP POLICY passkey_rollback ON step_up_challenges;
DROP POLICY passkey_rollback ON mfa_challenges;
DROP POLICY passkey_rollback ON human_sessions;
DROP POLICY passkey_rollback ON users;
DROP POLICY passkey_rollback ON installations;

DROP TABLE administrator_passkeys;
ALTER TABLE step_up_challenges DROP COLUMN webauthn_session;
DROP TRIGGER management_origin_changed ON installations;
DROP FUNCTION advance_management_generation();
ALTER TABLE mfa_challenges DROP COLUMN management_generation;
ALTER TABLE human_sessions DROP COLUMN management_generation;
ALTER TABLE installations DROP COLUMN management_generation;
