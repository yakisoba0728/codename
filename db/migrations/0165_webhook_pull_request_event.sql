-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
ALTER TABLE webhook_deliveries DROP CONSTRAINT webhook_deliveries_event_type_check;
ALTER TABLE webhook_deliveries ADD CONSTRAINT webhook_deliveries_event_type_check
    CHECK (event_type IN ('ping','push','pull_request'));

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
-- Fails while pull_request rows exist; Down never deletes deliveries.
ALTER TABLE webhook_deliveries DROP CONSTRAINT webhook_deliveries_event_type_check;
ALTER TABLE webhook_deliveries ADD CONSTRAINT webhook_deliveries_event_type_check
    CHECK (event_type IN ('ping','push'));
