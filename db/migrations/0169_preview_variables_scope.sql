-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- F-PRV-006 · preview-only variables live in one dedicated environment. preview_groups is empty in every
-- install at this point, so the NOT NULL columns need no backfill.
ALTER TABLE preview_groups
    ADD COLUMN project_id uuid NOT NULL,
    ADD COLUMN variables_environment_id uuid NOT NULL,
    ADD FOREIGN KEY (org_id, project_id, variables_environment_id) REFERENCES environments (org_id, project_id, id);

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
ALTER TABLE preview_groups DROP COLUMN variables_environment_id, DROP COLUMN project_id;
