-- +goose NO TRANSACTION
-- +goose Up
-- 감사 이력은 조직 단위로 발생 시각과 공개 ID 역순으로 읽고 같은 키를 커서로 삼는다. 내부 ID로 정렬하는 기존 색인으로는 깊은 페이지를 바로 찾을 수 없다.
-- 정리 블록과 마지막 검사의 이유는 audit_operation_index 이관에 적었다.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_catalog.pg_index
               WHERE indexrelid = pg_catalog.to_regclass('codename.audit_events_public_history') AND NOT indisvalid) THEN
        LOCK TABLE codename.audit_events IN SHARE UPDATE EXCLUSIVE MODE NOWAIT;
        ALTER INDEX codename.audit_events_public_history RENAME TO audit_events_public_history_invalid;
    END IF;
EXCEPTION WHEN lock_not_available THEN
    RAISE EXCEPTION 'could not replace invalid index audit_events_public_history: another goose run building it, VACUUM, ANALYZE or autovacuum holds codename.audit_events; the version was not recorded, run goose again after that ends'
        USING ERRCODE = 'lock_not_available';
END
$$;
-- +goose StatementEnd
DROP INDEX CONCURRENTLY IF EXISTS codename.audit_events_public_history_invalid;
CREATE INDEX CONCURRENTLY IF NOT EXISTS audit_events_public_history ON codename.audit_events (org_id, occurred_at DESC, public_id DESC);
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_catalog.pg_index
                   WHERE indexrelid = pg_catalog.to_regclass('codename.audit_events_public_history') AND indisvalid AND indisready) THEN
        RAISE EXCEPTION 'index codename.audit_events_public_history is not valid; the version was not recorded, run goose again after other goose runs end'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS codename.audit_events_public_history;
