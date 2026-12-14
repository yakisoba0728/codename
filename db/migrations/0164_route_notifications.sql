-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- Route changes alert like deployments and backups.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enqueue_operation_notifications() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, codename AS $fn$
DECLARE
    family text;
    transition record;
    generic text;
    specific text;
    recovery text;
BEGIN
    IF NEW.action IN ('planNotificationSet', 'planNotificationTest')
        OR (TG_OP = 'UPDATE' AND (NEW.finished_at IS NULL OR OLD.finished_at IS NOT NULL)) THEN
        RETURN NEW;
    END IF;
    family := CASE
        WHEN NEW.action IN ('planAppDeploy','planReleaseRollback') THEN 'deployment'
        WHEN NEW.action IN ('planBackupCreate','planBackupVerify') THEN 'backup'
        WHEN NEW.action IN ('planRouteSet','planRouteDelete') THEN 'route'
    END;
    -- Keep the same queued and terminal facts as ReadEventHistory, including
    -- operations that are already terminal when inserted.
    FOR transition IN
        SELECT * FROM (VALUES
            ('queued', CASE WHEN TG_OP = 'INSERT' THEN NEW.created_at END),
            (CASE NEW.phase WHEN 'Succeeded' THEN 'succeeded' WHEN 'Cancelled' THEN 'cancelled'
                            ELSE 'failed' END, NEW.finished_at)
        ) AS changes(kind, at) WHERE at IS NOT NULL
    LOOP
        generic := 'example.codename.operation.' || transition.kind;
        specific := 'example.codename.' || family || '.' || transition.kind;
        recovery := NULL;
        IF transition.kind = 'succeeded' AND family IS NOT NULL AND EXISTS (
            SELECT FROM notification_channels c WHERE c.org_id=NEW.org_id AND c.enabled
              AND 'example.codename.' || family || '.recovered' = ANY(c.event_types)
        ) THEN
            -- A successful rollback can recover a deployment. Archive creation
            -- and verification have different subjects and recover separately.
            -- A route is keyed by its own identity, and a set recovers only a set.
            SELECT CASE WHEN previous.phase <> 'Succeeded' THEN 'example.codename.' || family || '.recovered' END
            INTO recovery FROM operations previous
            WHERE previous.org_id=NEW.org_id AND previous.subject_id=NEW.subject_id AND previous.id<>NEW.id
              AND previous.trust_generation=NEW.trust_generation AND previous.finished_at<=NEW.finished_at
              AND previous.phase IN ('Succeeded','Failed','PartiallyApplied')
              AND (previous.action=NEW.action OR (family='deployment' AND previous.action IN ('planAppDeploy','planReleaseRollback')))
            ORDER BY previous.finished_at DESC, previous.id DESC LIMIT 1;
        END IF;
        INSERT INTO outbox (org_id, id, operation_id, event_kind, dedup_key, payload, trust_generation, created_at)
        SELECT NEW.org_id, gen_random_uuid(), NEW.id, 'operation.notification',
            NEW.id::text || '/' || transition.kind || '/' || c.id::text,
            jsonb_build_object('channel', c.id, 'generation', c.generation,
                'type', CASE WHEN recovery = ANY(c.event_types) THEN recovery
                             WHEN specific = ANY(c.event_types) THEN specific ELSE generic END),
            NEW.trust_generation, transition.at
        FROM notification_channels c
        WHERE c.org_id = NEW.org_id AND c.enabled
          AND (recovery = ANY(c.event_types) OR specific = ANY(c.event_types) OR generic = ANY(c.event_types))
        ON CONFLICT DO NOTHING;
        IF FOUND THEN
            INSERT INTO dispatch_organizations (org_id, installation_id, next_check_at)
            SELECT id, installation_id, clock_timestamp() FROM organizations WHERE id = NEW.org_id
            ON CONFLICT DO NOTHING;
        END IF;
    END LOOP;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enqueue_operation_notifications() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, codename AS $fn$
DECLARE
    family text;
    transition record;
    generic text;
    specific text;
    recovery text;
BEGIN
    IF NEW.action IN ('planNotificationSet', 'planNotificationTest')
        OR (TG_OP = 'UPDATE' AND (NEW.finished_at IS NULL OR OLD.finished_at IS NOT NULL)) THEN
        RETURN NEW;
    END IF;
    family := CASE
        WHEN NEW.action IN ('planAppDeploy','planReleaseRollback') THEN 'deployment'
        WHEN NEW.action IN ('planBackupCreate','planBackupVerify') THEN 'backup'
    END;
    -- Keep the same queued and terminal facts as ReadEventHistory, including
    -- operations that are already terminal when inserted.
    FOR transition IN
        SELECT * FROM (VALUES
            ('queued', CASE WHEN TG_OP = 'INSERT' THEN NEW.created_at END),
            (CASE NEW.phase WHEN 'Succeeded' THEN 'succeeded' WHEN 'Cancelled' THEN 'cancelled'
                            ELSE 'failed' END, NEW.finished_at)
        ) AS changes(kind, at) WHERE at IS NOT NULL
    LOOP
        generic := 'example.codename.operation.' || transition.kind;
        specific := 'example.codename.' || family || '.' || transition.kind;
        recovery := NULL;
        IF transition.kind = 'succeeded' AND family IS NOT NULL AND EXISTS (
            SELECT FROM notification_channels c WHERE c.org_id=NEW.org_id AND c.enabled
              AND 'example.codename.' || family || '.recovered' = ANY(c.event_types)
        ) THEN
            -- A successful rollback can recover a deployment. Archive creation
            -- and verification have different subjects and recover separately.
            SELECT CASE WHEN previous.phase <> 'Succeeded' THEN 'example.codename.' || family || '.recovered' END
            INTO recovery FROM operations previous
            WHERE previous.org_id=NEW.org_id AND previous.subject_id=NEW.subject_id AND previous.id<>NEW.id
              AND previous.trust_generation=NEW.trust_generation AND previous.finished_at<=NEW.finished_at
              AND previous.phase IN ('Succeeded','Failed','PartiallyApplied')
              AND (previous.action=NEW.action OR (family='deployment' AND previous.action IN ('planAppDeploy','planReleaseRollback')))
            ORDER BY previous.finished_at DESC, previous.id DESC LIMIT 1;
        END IF;
        INSERT INTO outbox (org_id, id, operation_id, event_kind, dedup_key, payload, trust_generation, created_at)
        SELECT NEW.org_id, gen_random_uuid(), NEW.id, 'operation.notification',
            NEW.id::text || '/' || transition.kind || '/' || c.id::text,
            jsonb_build_object('channel', c.id, 'generation', c.generation,
                'type', CASE WHEN recovery = ANY(c.event_types) THEN recovery
                             WHEN specific = ANY(c.event_types) THEN specific ELSE generic END),
            NEW.trust_generation, transition.at
        FROM notification_channels c
        WHERE c.org_id = NEW.org_id AND c.enabled
          AND (recovery = ANY(c.event_types) OR specific = ANY(c.event_types) OR generic = ANY(c.event_types))
        ON CONFLICT DO NOTHING;
        IF FOUND THEN
            INSERT INTO dispatch_organizations (org_id, installation_id, next_check_at)
            SELECT id, installation_id, clock_timestamp() FROM organizations WHERE id = NEW.org_id
            ON CONFLICT DO NOTHING;
        END IF;
    END LOOP;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
