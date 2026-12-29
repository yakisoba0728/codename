//go:build integration

package postgres_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/codename-dev/codename/internal/testkit"
)

func TestServerMetricMinutesMigration(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	version := migrationVersion(t, root, "_server_metric_minutes.sql")
	env := migrationEnv(t, dsns["migrator"], "codename_migrator")
	migrate := func(action string, target int64) {
		t.Helper()
		run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", env, "-dir", filepath.Join(root, "db/migrations"),
			"-table", "codename_migrations.goose_db_version", action, strconv.FormatInt(target, 10))
	}
	migrate("up-to", version-1)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	// A pre-upgrade writer has a live gauge but no trustworthy minute history.
	execute(t, ctx, admin, `UPDATE codename.agent_progress_checkpoints SET server_metrics_observed_at=now(),
        server_metrics_received_at=now(),server_cpu_millicores=0`)
	for range 2 {
		migrate("up-to", version)
		var ok bool
		require(t, admin.QueryRow(ctx, `SELECT counter=7 AND server_cpu_millicores=0
            AND num_nonnulls(server_network_for,server_metric_floor_at,server_metric_floor_session)=0
            AND NOT EXISTS (SELECT FROM codename.server_metric_minutes)
            AND (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='codename.server_metric_minutes'::regclass)
            AND has_table_privilege('codename_signer','codename.server_metric_minutes','INSERT')
            AND has_table_privilege('codename_signer','codename.server_metric_minutes','UPDATE')
            AND NOT has_table_privilege('codename_signer','codename.server_metric_minutes','DELETE')
            AND has_table_privilege('codename_api','codename.server_metric_minutes','SELECT')
            AND NOT has_table_privilege('codename_api','codename.server_metric_minutes','INSERT,UPDATE,DELETE')
            AND NOT has_table_privilege('codename_worker','codename.server_metric_minutes','SELECT')
            AND NOT has_column_privilege('codename_api','codename.agent_progress_checkpoints','server_network_for','SELECT')
            FROM codename.agent_progress_checkpoints`).Scan(&ok))
		if !ok {
			t.Fatal("upgrade changed checkpoint data, guessed observations or opened unrelated privileges")
		}
		// Old writers can keep updating the existing fields on the new schema.
		execute(t, ctx, admin, `UPDATE codename.agent_progress_checkpoints SET server_metrics_observed_at=now(),
            server_metrics_received_at=now(),server_cpu_millicores=0`)
		migrate("down-to", version-1)
		require(t, admin.QueryRow(ctx, `SELECT counter=7 AND server_cpu_millicores=0
            AND to_regclass('codename.server_metric_minutes') IS NULL
            AND NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid='codename.agent_progress_checkpoints'::regclass
                AND attname IN ('server_network_for','server_metric_floor_at','server_metric_floor_session') AND NOT attisdropped)
            FROM codename.agent_progress_checkpoints`).Scan(&ok))
		if !ok {
			t.Fatal("rollback changed the existing checkpoint or retained history storage")
		}
	}
}
