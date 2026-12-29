-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- 0182 · A revoked preview may only request retirement of its confirmed revision.
-- The foreign key on confirmed_revision_ref includes the entire application scope.
-- +goose StatementBegin
DO $$
DECLARE
    prior name;
BEGIN
    -- 0001 left this cross-column constraint unnamed. Resolve it by its
    -- columns on both the migration chain and the consolidated schema.
    SELECT conname INTO STRICT prior FROM pg_catalog.pg_constraint
    WHERE conrelid='codename.operations'::regclass AND contype='c'
      AND pg_get_constraintdef(oid) LIKE '%confirmed_revision_ref%'
      AND pg_get_constraintdef(oid) LIKE '%trigger_ref%'
      AND pg_get_constraintdef(oid) LIKE '%schedule_ref%';
    EXECUTE format('ALTER TABLE codename.operations DROP CONSTRAINT %I', prior);
END
$$;
-- +goose StatementEnd
ALTER TABLE operations
    DROP CONSTRAINT operations_authority_check,
    ADD CONSTRAINT operations_authority_check CHECK (authority IN ('managed','github-trigger','backup-scheduler','controller','preview-retire')),
    ADD CONSTRAINT operations_approval_binding CHECK (CASE authority
    WHEN 'managed' THEN num_nonnulls(trigger_ref, schedule_ref, confirmed_revision_ref) = 0
    WHEN 'github-trigger' THEN trigger_ref = authority_ref AND trigger_ref IS NOT NULL
        AND schedule_ref IS NULL AND confirmed_revision_ref IS NULL AND action = 'planAppDeploy'
    WHEN 'backup-scheduler' THEN schedule_ref = authority_ref AND schedule_ref IS NOT NULL
        AND trigger_ref IS NULL AND confirmed_revision_ref IS NULL AND action = 'planBackupCreate'
    WHEN 'controller' THEN confirmed_revision_ref = authority_ref AND confirmed_revision_ref IS NOT NULL
        AND scope_kind = 'environment' AND trigger_ref IS NULL AND schedule_ref IS NULL AND action = 'reconcile'
    WHEN 'preview-retire' THEN confirmed_revision_ref = authority_ref AND confirmed_revision_ref IS NOT NULL
        AND scope_kind = 'environment' AND trigger_ref IS NULL AND schedule_ref IS NULL
        AND subject_kind = 'Application' AND action = 'planAppScale'
    ELSE false END);
ALTER TABLE operation_authorizations
    DROP CONSTRAINT operation_authorizations_authority_check,
    ADD CONSTRAINT operation_authorizations_authority_check CHECK (authority IN ('managed','github-trigger','backup-scheduler','controller','preview-retire'));

ALTER TABLE preview_instances
    ADD COLUMN retire_after timestamptz NOT NULL DEFAULT clock_timestamp(),
    ADD COLUMN retire_failure text CHECK (retire_failure IN ('blocked','unavailable','capacity'));
GRANT UPDATE (retire_after, retire_failure) ON preview_instances TO codename_api;
CREATE INDEX preview_retirement_due ON preview_instances (org_id,retire_after,application_id)
    WHERE revoked_at IS NOT NULL AND retired_at IS NULL;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
-- Reject a downgrade that would remove the authority of a retained operation.
ALTER TABLE operations DROP CONSTRAINT operations_approval_binding,
    DROP CONSTRAINT operations_authority_check,
    ADD CONSTRAINT operations_authority_check CHECK (authority IN ('managed','github-trigger','backup-scheduler','controller')),
    ADD CONSTRAINT operations_approval_binding CHECK (CASE authority
    WHEN 'managed' THEN num_nonnulls(trigger_ref, schedule_ref, confirmed_revision_ref) = 0
    WHEN 'github-trigger' THEN trigger_ref = authority_ref AND trigger_ref IS NOT NULL
        AND schedule_ref IS NULL AND confirmed_revision_ref IS NULL AND action = 'planAppDeploy'
    WHEN 'backup-scheduler' THEN schedule_ref = authority_ref AND schedule_ref IS NOT NULL
        AND trigger_ref IS NULL AND confirmed_revision_ref IS NULL AND action = 'planBackupCreate'
    WHEN 'controller' THEN confirmed_revision_ref = authority_ref AND confirmed_revision_ref IS NOT NULL
        AND scope_kind = 'environment' AND trigger_ref IS NULL AND schedule_ref IS NULL AND action = 'reconcile'
    ELSE false END);
ALTER TABLE operation_authorizations
    DROP CONSTRAINT operation_authorizations_authority_check,
    ADD CONSTRAINT operation_authorizations_authority_check CHECK (authority IN ('managed','github-trigger','backup-scheduler','controller'));
ALTER TABLE preview_instances DROP COLUMN retire_after, DROP COLUMN retire_failure;
