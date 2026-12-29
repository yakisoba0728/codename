-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- 0180 · Keep admission separate from permission to run pull-request code.
ALTER TABLE preview_groups ADD COLUMN auto_deploy boolean NOT NULL DEFAULT false;
ALTER TABLE preview_groups ADD CONSTRAINT preview_deploy_enabled CHECK (NOT auto_deploy OR enabled);
ALTER TABLE preview_work
    ADD COLUMN dispatch_after timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN failure_code text CHECK (failure_code IN ('configuration','capacity','blocked','unavailable'));
CREATE INDEX preview_ready_dispatch ON preview_work (org_id, dispatch_after, id)
    WHERE consumed_at IS NULL AND effect='deploy';

-- Every candidate owns a fresh protected environment and immutable observation.
-- A signer sees only a deployment binding, never the webhook or variable scope.
CREATE TABLE preview_instances (
    org_id uuid NOT NULL,
    project_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    application_id uuid NOT NULL,
    group_id uuid NOT NULL,
    number integer NOT NULL,
    candidate_generation bigint NOT NULL CHECK (candidate_generation > 0),
    source_id uuid NOT NULL,
    observation_id uuid NOT NULL,
    base_branch text NOT NULL CHECK (length(base_branch) BETWEEN 1 AND 255),
    head_sha text NOT NULL CHECK (head_sha ~ '^[0-9a-f]{40}([0-9a-f]{24})?$'),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    retired_at timestamptz,
    stop_operation_id uuid,
    PRIMARY KEY (org_id, application_id),
    UNIQUE (org_id, environment_id),
    UNIQUE (org_id, group_id, number, candidate_generation),
    UNIQUE (org_id, observation_id),
    FOREIGN KEY (org_id, project_id, environment_id, application_id)
        REFERENCES applications (org_id, project_id, environment_id, id),
    FOREIGN KEY (org_id, group_id, number) REFERENCES preview_pulls (org_id, group_id, number),
    FOREIGN KEY (org_id, observation_id) REFERENCES trigger_observations (org_id, id),
    FOREIGN KEY (org_id, source_id) REFERENCES source_connections (org_id, id),
    FOREIGN KEY (org_id, stop_operation_id) REFERENCES operations (org_id, id),
    CHECK (retired_at IS NULL OR revoked_at IS NOT NULL)
);
CREATE INDEX preview_pending_cleanup ON preview_instances (org_id, revoked_at, application_id)
    WHERE revoked_at IS NOT NULL AND retired_at IS NULL;
ALTER TABLE preview_instances ENABLE ROW LEVEL SECURITY;
ALTER TABLE preview_instances FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON preview_instances TO codename_api
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
CREATE POLICY preview_approval ON preview_instances FOR SELECT TO codename_signer
    USING (org_id = tenant_org());
GRANT SELECT, INSERT, UPDATE (revoked_at, retired_at, stop_operation_id) ON preview_instances TO codename_api;
GRANT SELECT ON preview_instances TO codename_signer, codename_backup;

-- +goose StatementBegin
CREATE FUNCTION revoke_previous_preview() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, codename AS $$
BEGIN
    IF OLD.phase = 'active' AND (NEW.phase <> 'active'
        OR NEW.candidate_generation <> OLD.candidate_generation OR NEW.head_sha IS DISTINCT FROM OLD.head_sha) THEN
        UPDATE codename.preview_instances SET revoked_at = clock_timestamp()
        WHERE org_id = OLD.org_id AND group_id = OLD.group_id AND number = OLD.number
          AND candidate_generation = OLD.candidate_generation AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER preview_revoke_on_change AFTER UPDATE OF phase, candidate_generation, head_sha ON preview_pulls
    FOR EACH ROW EXECUTE FUNCTION revoke_previous_preview();

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
-- A downgrade must never orphan a protected application or its history.
ALTER TABLE preview_instances ADD CONSTRAINT preview_down_empty CHECK (false);
DROP TRIGGER preview_revoke_on_change ON preview_pulls;
DROP FUNCTION revoke_previous_preview();
DROP TABLE preview_instances;
ALTER TABLE preview_work DROP COLUMN dispatch_after, DROP COLUMN failure_code;
ALTER TABLE preview_groups DROP COLUMN auto_deploy;
