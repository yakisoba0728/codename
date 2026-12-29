-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- 0185 · Explicit runtime key selection for isolated PR environments.
ALTER TABLE preview_groups ADD COLUMN runtime_keys text[] NOT NULL DEFAULT '{}'
    CHECK (cardinality(runtime_keys) <= 64 AND array_position(runtime_keys,NULL) IS NULL);
CREATE INDEX preview_live_capacity ON preview_instances (org_id,group_id,number)
    WHERE retired_at IS NULL;
ALTER TABLE preview_instances
    ADD COLUMN variables_environment_id uuid,
    ADD COLUMN runtime_versions jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(runtime_versions)='object'),
    ADD CONSTRAINT preview_runtime_scope CHECK (runtime_versions='{}' OR
        (variables_environment_id IS NOT NULL AND variables_environment_id<>environment_id)),
    ADD FOREIGN KEY (org_id,project_id,variables_environment_id)
        REFERENCES environments (org_id,project_id,id);
-- An approved instance pins version identifiers, never ciphertext. Neither
-- operator edits to the group nor later rotations rewrite this grant.
CREATE POLICY preview_runtime_scope ON preview_instances FOR SELECT TO codename_worker
    USING (org_id=tenant_org());
GRANT SELECT (org_id,project_id,environment_id,application_id,variables_environment_id,runtime_versions,
              expires_at,revoked_at,retired_at) ON preview_instances TO codename_worker;

-- Shared by source intake, Docker placement, the worker and the signer.
-- A preview environment replaces the ordinary project/environment fallback
-- with a single grant for its application, key and version.
-- +goose StatementBegin
CREATE FUNCTION runtime_secret_in_scope(
    target_org uuid, target_project uuid, target_env uuid, target_app uuid,
    ref_project uuid, ref_env uuid, ref_key text, ref_version uuid, ref_purpose text)
RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER
SET search_path = pg_catalog, codename
AS $$
    SELECT CASE WHEN pr.application_id IS NULL THEN
        (ref_project IS NULL OR ref_project=target_project) AND (ref_env IS NULL OR ref_env=target_env)
    ELSE
        (pr.project_id,pr.application_id)=(target_project,target_app)
        AND pr.revoked_at IS NULL AND pr.retired_at IS NULL AND pr.expires_at>statement_timestamp()
        AND ref_purpose='runtime' AND ref_project=target_project AND ref_env=pr.variables_environment_id
        AND pr.runtime_versions->>ref_key=ref_version::text
    END
    FROM (SELECT 1) anchor
    LEFT JOIN codename.preview_instances pr ON (pr.org_id,pr.environment_id)=(target_org,target_env)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION runtime_secret_in_scope(uuid,uuid,uuid,uuid,uuid,uuid,text,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION runtime_secret_in_scope(uuid,uuid,uuid,uuid,uuid,uuid,text,uuid,text)
    TO codename_api,codename_worker,codename_signer;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
-- Refuse to discard grants in a rollback with configured or used secrets.
ALTER TABLE preview_groups ADD CONSTRAINT preview_keys_unused CHECK (cardinality(runtime_keys)=0);
ALTER TABLE preview_instances ADD CONSTRAINT preview_pins_unused CHECK (runtime_versions='{}');
DROP FUNCTION runtime_secret_in_scope(uuid,uuid,uuid,uuid,uuid,uuid,text,uuid,text);
REVOKE SELECT (org_id,project_id,environment_id,application_id,variables_environment_id,runtime_versions,
               expires_at,revoked_at,retired_at) ON preview_instances FROM codename_worker;
DROP POLICY preview_runtime_scope ON preview_instances;
ALTER TABLE preview_instances DROP COLUMN variables_environment_id, DROP COLUMN runtime_versions;
DROP INDEX preview_live_capacity;
ALTER TABLE preview_groups DROP COLUMN runtime_keys;
