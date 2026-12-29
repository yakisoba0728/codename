-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- Neither a missing sample nor a rejected timestamp may lower the high-water
-- mark for this session. Session identifiers are fresh on every handshake.
ALTER TABLE agent_progress_checkpoints
    ADD COLUMN server_metric_floor_session uuid,
    ADD COLUMN server_metric_floor_at timestamptz,
    ADD COLUMN server_network_for uuid,
    ADD CONSTRAINT server_metric_floor_pair CHECK
        ((server_metric_floor_session IS NULL) = (server_metric_floor_at IS NULL));

-- One slot per UTC minute of the hour, shared by every role of the server.
-- Role changes and reconnects cannot grow the ring. Each slot contains a
-- single complete or partial snapshot, never a mixture of independent gauges.
CREATE TABLE server_metric_minutes (
    org_id uuid NOT NULL,
    server_id uuid NOT NULL,
    slot smallint NOT NULL CHECK (slot BETWEEN 0 AND 59),
    minute_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    target_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    enrollment_generation generation_no NOT NULL,
    trust_generation generation_no NOT NULL,
    session_id uuid NOT NULL,
    observed_at timestamptz,
    cpu_millicores bigint CHECK (cpu_millicores >= 0),
    memory_bytes bigint CHECK (memory_bytes >= 0),
    disk_bytes bigint CHECK (disk_bytes >= 0),
    network_rx_bytes bigint CHECK (network_rx_bytes >= 0),
    network_tx_bytes bigint CHECK (network_tx_bytes >= 0),
    had_gap boolean NOT NULL,
    clock_anomaly boolean NOT NULL,
    session_changed boolean NOT NULL,
    PRIMARY KEY (org_id, server_id, slot),
    FOREIGN KEY (org_id, target_id, server_id) REFERENCES targets (org_id, id, server_id),
    FOREIGN KEY (org_id, agent_id, target_id) REFERENCES agents (org_id, id, target_id),
    CHECK (minute_at = date_trunc('minute', received_at, 'UTC')
        AND slot = extract(minute FROM received_at AT TIME ZONE 'UTC')),
    CHECK ((observed_at IS NULL) = (num_nonnulls(cpu_millicores, memory_bytes, disk_bytes) = 0)),
    CHECK ((network_rx_bytes IS NULL) = (network_tx_bytes IS NULL)
        AND (observed_at IS NOT NULL OR network_rx_bytes IS NULL))
) WITH (fillfactor = 80);
ALTER TABLE server_metric_minutes ENABLE ROW LEVEL SECURITY;
ALTER TABLE server_metric_minutes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON server_metric_minutes TO codename_signer
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
CREATE POLICY inventory_read ON server_metric_minutes FOR SELECT TO codename_api
    USING (org_id = tenant_org());
GRANT SELECT, INSERT, UPDATE ON server_metric_minutes TO codename_signer;
GRANT SELECT ON server_metric_minutes TO codename_api, codename_backup;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
DROP TABLE server_metric_minutes;
ALTER TABLE agent_progress_checkpoints
    DROP CONSTRAINT server_metric_floor_pair,
    DROP COLUMN server_metric_floor_session,
    DROP COLUMN server_metric_floor_at,
    DROP COLUMN server_network_for;
