-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- 0171 · N3 보류된 시크릿 전달의 세션 검토
-- API의 보류 검토는 서명자와 같은 증거를 다시 계산한다. 전달의 용도, 노드의 현재 세션, 영수증이
-- 어느 세션에서 발행됐는지(영수증 본문)가 필요하다. 쓰기 권한은 더하지 않는다.
GRANT SELECT (delivery_purpose) ON step_signing_intents TO codename_api;
GRANT SELECT (active_session_id) ON agent_progress_checkpoints TO codename_api;
GRANT SELECT (report_signing_bytes) ON work_receipts TO codename_api;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;

REVOKE SELECT (report_signing_bytes) ON work_receipts FROM codename_api;
REVOKE SELECT (active_session_id) ON agent_progress_checkpoints FROM codename_api;
REVOKE SELECT (delivery_purpose) ON step_signing_intents FROM codename_api;
