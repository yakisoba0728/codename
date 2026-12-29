-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- Keep the claim's authority with the attempt so readers can suppress retries
-- after a channel change or restore without reading the worker's outbox.
ALTER TABLE notification_deliveries
    ADD COLUMN failure_code text,
    ADD COLUMN channel_generation bigint CHECK (channel_generation > 0),
    ADD COLUMN trust_generation bigint CHECK (trust_generation > 0),
    ADD CONSTRAINT notification_failure_code CHECK (
        failure_code IS NULL OR (outcome <> 'delivered' AND (
            failure_code IN ('credential', 'destination', 'invalid-request', 'network', 'timeout', 'lease-expired', 'result-unknown')
            OR failure_code ~ '^http-[1345][0-9]{2}$'
        ))
    );
CREATE INDEX notification_delivery_history ON notification_deliveries (org_id, channel_id, created_at DESC, id DESC);

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
DROP INDEX notification_delivery_history;
ALTER TABLE notification_deliveries
    DROP CONSTRAINT notification_failure_code,
    DROP COLUMN failure_code,
    DROP COLUMN channel_generation,
    DROP COLUMN trust_generation;
