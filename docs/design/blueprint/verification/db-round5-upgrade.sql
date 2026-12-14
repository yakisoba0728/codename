-- +goose Up
-- BP4 재현용 순번 이관. 해당 제품 회차의 이관 사슬 다음에 적용한다.
SET LOCAL search_path = codename, pg_catalog;

ALTER POLICY scoped_lookup ON users TO codename_api, codename_worker, codename_signer;
CREATE POLICY recovery_user_scope ON users TO codename_recovery
    USING (installation_id = codename.local_installation())
    WITH CHECK (installation_id = codename.local_installation());
CREATE POLICY recovery_user_disable ON users AS RESTRICTIVE FOR UPDATE TO codename_recovery
    USING (true) WITH CHECK (disabled_at IS NOT NULL);
CREATE POLICY recovery_membership_revoke ON memberships AS RESTRICTIVE FOR UPDATE TO codename_recovery
    USING (true) WITH CHECK (revoked_at IS NOT NULL);
CREATE POLICY recovery_grant_revoke ON project_grants AS RESTRICTIVE FOR UPDATE TO codename_recovery
    USING (true) WITH CHECK (revoked_at IS NOT NULL);
GRANT SELECT (id, installation_id, disabled_at), UPDATE (disabled_at) ON users TO codename_recovery;
GRANT SELECT (org_id, user_id, revoked_at), UPDATE (revoked_at) ON memberships TO codename_recovery;
GRANT SELECT (org_id, project_id, user_id, revoked_at), UPDATE (revoked_at) ON project_grants TO codename_recovery;

GRANT SELECT (trust_generation) ON recovery_states TO codename_api;
GRANT SELECT (installation_id, cause, stage, trust_generation) ON recovery_states TO codename_worker, codename_signer;
ALTER POLICY recovery_state_read ON recovery_states TO codename_api, codename_worker, codename_signer, codename_recovery;

REVOKE UPDATE (lookup_started_at) ON trigger_observation_heads FROM codename_api;
ALTER TABLE trigger_observation_heads
    ALTER COLUMN head_sha DROP NOT NULL,
    ALTER COLUMN transition_no DROP NOT NULL,
    ADD COLUMN lookup_fence_no seq_no NOT NULL DEFAULT 0,
    ADD COLUMN lookup_expires_at timestamptz,
    ADD COLUMN lookup_pending boolean NOT NULL DEFAULT false,
    ADD COLUMN accepted_etag text,
    ADD FOREIGN KEY (org_id, source_id) REFERENCES source_connections (org_id, id),
    ADD CHECK (length(source_ref) BETWEEN 1 AND 255),
    ADD CONSTRAINT trigger_head_observation_pair CHECK ((head_sha IS NULL) = (transition_no IS NULL)),
    ADD CONSTRAINT trigger_head_etag_observed CHECK (accepted_etag IS NULL OR transition_no IS NOT NULL),
    ADD CONSTRAINT trigger_head_fence_active CHECK (lookup_expires_at IS NULL OR lookup_fence_no > 0);
ALTER TABLE trigger_observation_heads DROP COLUMN lookup_started_at;
GRANT UPDATE (lookup_fence_no, lookup_expires_at, lookup_pending, accepted_etag)
    ON trigger_observation_heads TO codename_api;

ALTER TABLE operation_steps ADD COLUMN provider_attempt_started_at timestamptz;
GRANT UPDATE (provider_attempt_started_at) ON operation_steps TO codename_worker;

-- 질의 28보다 앞선 c4dee239 판과 그 후의 적용 이력을 같은 권한으로 맞춘다.
-- 기존 위치의 1세대 자격 파일은 이관 실행 전에 로컬 set 절차로 준비한다.
ALTER TABLE recovery_checkpoint_destinations ADD COLUMN credential_generation generation_no NOT NULL DEFAULT 1;
ALTER TABLE recovery_checkpoint_destinations ALTER COLUMN credential_generation DROP DEFAULT;
REVOKE SELECT, SELECT (installation_id, endpoint, bucket, org_id, verified_at)
    ON recovery_checkpoint_destinations FROM codename_api, codename_signer;
REVOKE SELECT ON recovery_checkpoint_destinations FROM codename_worker;
GRANT SELECT (installation_id, verified_at) ON recovery_checkpoint_destinations TO codename_api;
GRANT SELECT ON recovery_checkpoint_entries TO codename_worker;
GRANT SELECT (installation_id, endpoint, bucket, org_id, verified_at, credential_generation)
    ON recovery_checkpoint_destinations TO codename_worker;
