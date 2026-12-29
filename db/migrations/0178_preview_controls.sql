-- +goose Up
SET LOCAL search_path = codename, pg_catalog;
-- 0178 · Allow a reviewed pause of PR admission and retire live candidates.
ALTER TABLE preview_groups
    DROP CONSTRAINT preview_groups_org_id_source_id_key,
    ADD COLUMN enabled boolean NOT NULL DEFAULT true,
    ADD CONSTRAINT preview_template_unique UNIQUE (org_id, application_id);
CREATE UNIQUE INDEX preview_enabled_source ON preview_groups (org_id, source_id) WHERE enabled;
ALTER TABLE preview_pulls DROP CONSTRAINT preview_pulls_reason_check,
    ADD CONSTRAINT preview_pulls_reason_check CHECK (reason IN ('closed', 'fork', 'base-branch', 'expired', 'disabled'));
ALTER TABLE preview_work DROP CONSTRAINT preview_work_reason_check,
    ADD CONSTRAINT preview_work_reason_check CHECK (reason IN ('closed', 'fork', 'base-branch', 'expired', 'disabled'));
CREATE INDEX preview_retired_by_group ON preview_pulls (org_id, group_id, number DESC) WHERE phase = 'retired';

-- +goose Down
SET LOCAL search_path = codename, pg_catalog;
DROP INDEX preview_retired_by_group, preview_enabled_source;
-- Preserve retirement evidence. A downgrade requires all disabled groups to
-- have been explicitly enabled and disabled retirements to be absent.
ALTER TABLE preview_groups ADD CONSTRAINT preview_downgrade_enabled CHECK (enabled);
ALTER TABLE preview_pulls DROP CONSTRAINT preview_pulls_reason_check,
    ADD CONSTRAINT preview_pulls_reason_check CHECK (reason IN ('closed', 'fork', 'base-branch', 'expired'));
ALTER TABLE preview_work DROP CONSTRAINT preview_work_reason_check,
    ADD CONSTRAINT preview_work_reason_check CHECK (reason IN ('closed', 'fork', 'base-branch', 'expired'));
ALTER TABLE preview_groups DROP COLUMN enabled, DROP CONSTRAINT preview_template_unique,
    ADD UNIQUE (org_id, source_id);
