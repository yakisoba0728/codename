-- +goose Up
-- 0188 · Only the preview triggers need these functions. The read-only
-- backup role must not inherit EXECUTE on any application routine.
REVOKE EXECUTE ON FUNCTION codename.revoke_previous_preview(),
    codename.record_preview_revocation(), codename.withdraw_preview_access() FROM PUBLIC;

-- +goose Down
-- Keep the reduced permissions on rollback. The earlier migrations drop
-- the triggers and their functions together when their tables are removed.
SELECT 1;
