//go:build integration

package postgres_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/testkit"
)

// TestPostgresBackupSchedule runs the daily backup scheduler against the shipped migration
// chain with the actual API and worker logins. The full adapter run covers it as well.
func TestPostgresBackupSchedule(t *testing.T) {
	if os.Getenv("CN_TEST_PG_ADAPTER_BINARY") == "" {
		t.Skip("set CN_TEST_PG_ADAPTER_BINARY to the compiled adapter tests")
	}
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", migrationEnv(t, dsns["migrator"], "codename_migrator"),
		"-dir", filepath.Join(root, "db/migrations"), "-table", "codename_migrations.goose_db_version", "up")
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	runAdapter(t, ctx, dsns, dsn, "-test.run=^TestBackupSchedule")
}
