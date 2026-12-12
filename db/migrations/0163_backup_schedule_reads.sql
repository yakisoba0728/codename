-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- The API's daily backup scheduler admits a slot and its operation in one statement and
-- reads back the slot it inserted. The worker already reads slots to authorize the run.
GRANT SELECT ON scheduled_actions TO codename_api;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
REVOKE SELECT ON scheduled_actions FROM codename_api;
