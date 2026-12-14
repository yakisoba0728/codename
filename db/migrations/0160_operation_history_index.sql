-- +goose NO TRANSACTION
-- +goose Up
-- 조직 전체 작업 목록은 프로젝트와 앱의 경계를 넘어 생성 시각과 작업 ID 역순으로 읽는다.
-- 정리 블록과 마지막 검사의 이유는 audit_operation_index 이관에 적었다.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_catalog.pg_index
               WHERE indexrelid = pg_catalog.to_regclass('codename.operations_org_history') AND NOT indisvalid) THEN
        LOCK TABLE codename.operations IN SHARE UPDATE EXCLUSIVE MODE NOWAIT;
        ALTER INDEX codename.operations_org_history RENAME TO operations_org_history_invalid;
    END IF;
EXCEPTION WHEN lock_not_available THEN
    RAISE EXCEPTION 'could not replace invalid index operations_org_history: another goose run building it, VACUUM, ANALYZE or autovacuum holds codename.operations; the version was not recorded, run goose again after that ends'
        USING ERRCODE = 'lock_not_available';
END
$$;
-- +goose StatementEnd
DROP INDEX CONCURRENTLY IF EXISTS codename.operations_org_history_invalid;
CREATE INDEX CONCURRENTLY IF NOT EXISTS operations_org_history ON codename.operations (org_id, created_at DESC, id DESC);
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_catalog.pg_index
                   WHERE indexrelid = pg_catalog.to_regclass('codename.operations_org_history') AND indisvalid AND indisready) THEN
        RAISE EXCEPTION 'index codename.operations_org_history is not valid; the version was not recorded, run goose again after other goose runs end'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS codename.operations_org_history;
