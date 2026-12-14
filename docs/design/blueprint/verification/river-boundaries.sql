-- river-access.sql 적용 뒤 확인하는 합성 전달 행과 설치 범위다.
DO $catalog$
DECLARE
    relation record;
    suffix text;
    privilege text;
    refusals integer := 0;
BEGIN
    FOR relation IN SELECT c.oid, c.relname, c.relrowsecurity, c.relforcerowsecurity, r.rolname
        FROM pg_class c JOIN pg_roles r ON r.oid=c.relowner
        WHERE c.relnamespace='codename_queue'::regnamespace AND c.relkind='r'
    LOOP
        IF NOT (relation.relrowsecurity AND relation.relforcerowsecurity)
            OR relation.rolname <> 'codename_migrator'
            OR (relation.relname <> 'river_migration') <>
                has_table_privilege('codename_worker',relation.oid,'SELECT, INSERT, UPDATE, DELETE')
        THEN RAISE EXCEPTION 'River table boundary: %', relation.relname; END IF;
        FOREACH suffix IN ARRAY ARRAY['api','signer','gateway','recovery']
        LOOP
            FOREACH privilege IN ARRAY ARRAY['SELECT','INSERT','UPDATE','DELETE']
            LOOP
                IF has_table_privilege('codename_' || suffix,relation.oid,privilege) THEN
                    RAISE EXCEPTION 'River privilege boundary: % % %', suffix, privilege, relation.relname;
                END IF;
                refusals := refusals + 1;
            END LOOP;
        END LOOP;
    END LOOP;
    IF refusals <> 80 THEN RAISE EXCEPTION 'River role matrix: %', refusals; END IF;
    RAISE NOTICE 'River 카탈로그 5표, 비worker 권한 거부 80건';
END
$catalog$;

\connect - worker_login
BEGIN;
SET LOCAL ROLE codename_worker;
SET LOCAL search_path TO pg_catalog,codename_queue;
SELECT set_config('app.queue_installation_id','00000000-0000-4000-8000-000000000001',true);
INSERT INTO river_job (kind, args) VALUES ('fixture_delivery','{}'::jsonb);
INSERT INTO river_notification (topic, payload) VALUES ('fixture_delivery','{}');
DO $delivery$
BEGIN
    IF (SELECT count(*) FROM river_job WHERE kind='fixture_delivery') <> 1
        OR (SELECT count(*) FROM river_notification WHERE topic='fixture_delivery') <> 1
    THEN RAISE EXCEPTION 'worker delivery INSERT failed'; END IF;
    PERFORM set_config('app.queue_installation_id','00000000-0000-4000-8000-000000000002',true);
    IF EXISTS (SELECT FROM river_job) THEN RAISE EXCEPTION 'wrong installation sees queue'; END IF;
    PERFORM set_config('app.queue_installation_id','',true);
    IF EXISTS (SELECT FROM river_job) THEN RAISE EXCEPTION 'missing installation sees queue'; END IF;
    RAISE NOTICE 'worker 큐 쓰기·정상 설치 조회 성공, 다른/미설정 설치 조회 0';
END
$delivery$;
ROLLBACK;
