-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

-- A hold can recur within one operation. All channels for one transition
-- share its incident but select their own most specific subscription.
-- +goose StatementBegin
CREATE FUNCTION enqueue_held_notifications() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, codename AS $fn$
DECLARE
    family text;
    generic CONSTANT text := 'example.codename.operation.held';
    specific text;
    incident uuid;
    occurred_at timestamptz;
BEGIN
    IF NEW.action IN ('planNotificationSet', 'planNotificationTest')
        OR (TG_OP = 'UPDATE' AND OLD.phase = 'Held') THEN
        RETURN NEW;
    END IF;
    family := CASE
        WHEN NEW.action IN ('planAppDeploy','planReleaseRollback') THEN 'deployment'
        WHEN NEW.action IN ('planBackupCreate','planBackupVerify') THEN 'backup'
        WHEN NEW.action IN ('planRouteSet','planRouteDelete') THEN 'route'
    END;
    specific := 'example.codename.' || family || '.held';
    incident := gen_random_uuid();
    occurred_at := clock_timestamp();
    INSERT INTO outbox (org_id, id, operation_id, event_kind, dedup_key, payload, trust_generation, created_at)
    SELECT NEW.org_id, gen_random_uuid(), NEW.id, 'operation.notification',
        NEW.id::text || '/held/' || incident::text || '/' || c.id::text,
        jsonb_build_object('channel', c.id, 'generation', c.generation, 'incident', incident,
            'type', CASE WHEN specific = ANY(c.event_types) THEN specific ELSE generic END),
        NEW.trust_generation, occurred_at
    FROM notification_channels c
    WHERE c.org_id = NEW.org_id AND c.enabled
      AND (specific = ANY(c.event_types) OR generic = ANY(c.event_types))
    ON CONFLICT DO NOTHING;
    IF FOUND THEN
        INSERT INTO dispatch_organizations (org_id, installation_id, next_check_at)
        SELECT id, installation_id, clock_timestamp() FROM organizations WHERE id = NEW.org_id
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
REVOKE EXECUTE ON FUNCTION enqueue_held_notifications() FROM PUBLIC;
CREATE TRIGGER enqueue_held_notifications AFTER INSERT OR UPDATE OF phase ON operations
    FOR EACH ROW WHEN (current_user <> 'codename_recovery' AND NEW.phase = 'Held' AND NEW.finished_at IS NULL)
    EXECUTE FUNCTION enqueue_held_notifications();

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
DROP TRIGGER enqueue_held_notifications ON operations;
DROP FUNCTION enqueue_held_notifications();
