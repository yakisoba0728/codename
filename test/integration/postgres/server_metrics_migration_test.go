//go:build integration

package postgres_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/codename-dev/codename/internal/testkit"
)

// An existing checkpoint survives both directions. The upgrade must not
// invent samples for older agents or retain telemetry across a rollback.
func TestServerMetricsMigration(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	version := migrationVersion(t, root, "_server_metrics.sql")
	env := migrationEnv(t, dsns["migrator"], "codename_migrator")
	migrate := func(action string, target int64) {
		t.Helper()
		run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", env, "-dir", filepath.Join(root, "db/migrations"),
			"-table", "codename_migrations.goose_db_version", action, strconv.FormatInt(target, 10))
	}
	migrate("up-to", version-1)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	for range 2 {
		migrate("up-to", version)
		var preserved bool
		require(t, admin.QueryRow(ctx, `SELECT counter=7 AND num_nonnulls(server_metrics_observed_at,
            server_metrics_received_at,server_cpu_millicores,server_memory_bytes,server_disk_bytes)=0
            FROM codename.agent_progress_checkpoints`).Scan(&preserved))
		if !preserved {
			t.Fatal("migration changed journal progress or made up metrics")
		}
		execute(t, ctx, admin, `UPDATE codename.agent_progress_checkpoints SET server_metrics_observed_at=now(),
            server_metrics_received_at=now(),server_cpu_millicores=0`)
		migrate("down-to", version-1)
		var removed bool
		require(t, admin.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM pg_attribute
            WHERE attrelid='codename.agent_progress_checkpoints'::regclass AND attname LIKE 'server_%' AND NOT attisdropped)
            AND NOT has_column_privilege('codename_api','codename.agent_progress_checkpoints','session_heartbeat_at','SELECT')`).Scan(&removed))
		if !removed {
			t.Fatal("rollback retained metric storage or grants")
		}
	}
}
