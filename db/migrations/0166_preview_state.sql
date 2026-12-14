-- +goose Up
SET LOCAL search_path = codename, pg_catalog;

CREATE TABLE preview_groups (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    source_id uuid NOT NULL,
    application_id uuid NOT NULL,
    placement_group_id uuid NOT NULL,
    runtime runtime_kind GENERATED ALWAYS AS ('docker') STORED,
    ttl_seconds integer NOT NULL DEFAULT 259200 CHECK (ttl_seconds BETWEEN 3600 AND 2592000),
    max_active integer NOT NULL DEFAULT 5 CHECK (max_active BETWEEN 1 AND 100),
    generation generation_no NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (org_id, id),
    UNIQUE (org_id, source_id),
    FOREIGN KEY (org_id, source_id) REFERENCES source_connections (org_id, id),
    FOREIGN KEY (org_id, application_id) REFERENCES applications (org_id, id),
    FOREIGN KEY (org_id, placement_group_id, runtime) REFERENCES placement_groups (org_id, id, runtime)
);
CREATE TABLE preview_pulls (
    org_id uuid NOT NULL,
    group_id uuid NOT NULL,
    number integer NOT NULL CHECK (number BETWEEN 1 AND 2147483647),
    phase text NOT NULL DEFAULT 'absent' CHECK (phase IN ('absent', 'active', 'retired')),
    candidate_generation bigint NOT NULL DEFAULT 0 CHECK (candidate_generation >= 0),
    head_sha text CHECK (head_sha ~ '^[0-9a-f]{40}([0-9a-f]{24})?$'),
    reason text CHECK (reason IN ('closed', 'fork', 'base-branch', 'expired')),
    observed_fence_no seq_no NOT NULL DEFAULT 0,
    lookup_fence_no seq_no NOT NULL DEFAULT 0,
    lookup_expires_at timestamptz,
    lookup_pending boolean NOT NULL DEFAULT false,
    expires_at timestamptz,
    PRIMARY KEY (org_id, group_id, number),
    FOREIGN KEY (org_id, group_id) REFERENCES preview_groups (org_id, id),
    CONSTRAINT preview_pull_fence_active CHECK (lookup_expires_at IS NULL OR lookup_fence_no > 0),
    CONSTRAINT preview_pull_absent CHECK ((phase = 'absent') = (candidate_generation = 0)),
    CONSTRAINT preview_pull_active CHECK ((phase = 'active') = (expires_at IS NOT NULL AND head_sha IS NOT NULL)),
    CONSTRAINT preview_pull_retired CHECK ((phase = 'retired') = (reason IS NOT NULL))
);
CREATE INDEX preview_pulls_active ON preview_pulls (org_id, group_id) WHERE phase = 'active';
CREATE TABLE preview_work (
    org_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    group_id uuid NOT NULL,
    number integer NOT NULL,
    effect text NOT NULL CHECK (effect IN ('deploy', 'retire')),
    candidate_generation bigint NOT NULL CHECK (candidate_generation > 0),
    head_sha text CHECK (head_sha ~ '^[0-9a-f]{40}([0-9a-f]{24})?$'),
    reason text CHECK (reason IN ('closed', 'fork', 'base-branch', 'expired')),
    observed_fence_no seq_no NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    operation_id uuid,
    consumed_at timestamptz,
    PRIMARY KEY (org_id, id),
    UNIQUE (org_id, group_id, number, effect, candidate_generation),
    FOREIGN KEY (org_id, group_id, number) REFERENCES preview_pulls (org_id, group_id, number),
    FOREIGN KEY (org_id, operation_id) REFERENCES operations (org_id, id),
    CONSTRAINT preview_work_deploy CHECK ((effect = 'deploy') = (head_sha IS NOT NULL)),
    CONSTRAINT preview_work_retire CHECK ((effect = 'retire') = (reason IS NOT NULL))
);
CREATE INDEX preview_work_unconsumed ON preview_work (org_id, created_at, id) WHERE consumed_at IS NULL;
ALTER TABLE preview_groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE preview_groups FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON preview_groups TO codename_api
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
ALTER TABLE preview_pulls ENABLE ROW LEVEL SECURITY;
ALTER TABLE preview_pulls FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON preview_pulls TO codename_api
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
ALTER TABLE preview_work ENABLE ROW LEVEL SECURITY;
ALTER TABLE preview_work FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON preview_work TO codename_api
    USING (org_id = tenant_org()) WITH CHECK (org_id = tenant_org());
GRANT SELECT, INSERT, UPDATE ON preview_groups, preview_pulls, preview_work TO codename_api;
GRANT SELECT ON preview_groups, preview_pulls, preview_work TO codename_backup;

-- +goose Down
DROP TABLE codename.preview_work, codename.preview_pulls, codename.preview_groups;
