-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
ALTER TABLE approved_docker_placement_members
    ADD COLUMN restart_ordinal seq_no NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE codename.approved_docker_placement_members DROP COLUMN restart_ordinal;
