-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
ALTER TABLE agent_progress_checkpoints
    ADD COLUMN server_metrics_received_at timestamptz,
    ADD COLUMN server_metrics_observed_at timestamptz,
    ADD COLUMN server_cpu_millicores bigint CHECK (server_cpu_millicores >= 0),
    ADD COLUMN server_memory_bytes bigint CHECK (server_memory_bytes >= 0),
    ADD COLUMN server_disk_bytes bigint CHECK (server_disk_bytes >= 0),
    ADD CONSTRAINT server_metrics_sample CHECK (
        (server_metrics_observed_at IS NULL AND server_metrics_received_at IS NULL
            AND num_nonnulls(server_cpu_millicores, server_memory_bytes, server_disk_bytes) = 0)
        OR (server_metrics_observed_at IS NOT NULL AND server_metrics_received_at IS NOT NULL
            AND num_nonnulls(server_cpu_millicores, server_memory_bytes, server_disk_bytes) > 0)
    );
GRANT SELECT (session_live_until, session_heartbeat_at, observation_lease_until,
    server_metrics_received_at, server_metrics_observed_at, server_cpu_millicores, server_memory_bytes, server_disk_bytes)
    ON agent_progress_checkpoints TO codename_api;

-- +goose Down
REVOKE SELECT (session_live_until, session_heartbeat_at, observation_lease_until)
    ON codename.agent_progress_checkpoints FROM codename_api;
ALTER TABLE codename.agent_progress_checkpoints
    DROP CONSTRAINT server_metrics_sample,
    DROP COLUMN server_metrics_received_at,
    DROP COLUMN server_metrics_observed_at,
    DROP COLUMN server_cpu_millicores,
    DROP COLUMN server_memory_bytes,
    DROP COLUMN server_disk_bytes;
