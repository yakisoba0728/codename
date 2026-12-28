-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- 볼륨 마운트가 있는 Docker 일은 에이전트가 검증된 hello에서 docker-volume-revisions를 광고한 세션에서만 만든다.
-- 다른 세션 능력 플래그와 같이 세션이 바뀌면 지워지며, 기존 행은 false로 시작해 다음 hello가 다시 확인한다.
ALTER TABLE agent_progress_checkpoints
    ADD COLUMN docker_volume_capable boolean NOT NULL DEFAULT false;

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
ALTER TABLE agent_progress_checkpoints DROP COLUMN docker_volume_capable;
