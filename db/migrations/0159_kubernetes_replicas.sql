-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
ALTER TABLE agent_progress_checkpoints ADD COLUMN kubernetes_replicas_capable boolean NOT NULL DEFAULT false;
GRANT SELECT (kubernetes_replicas_capable) ON agent_progress_checkpoints TO codename_api;

-- +goose Down
ALTER TABLE codename.agent_progress_checkpoints DROP COLUMN kubernetes_replicas_capable;
