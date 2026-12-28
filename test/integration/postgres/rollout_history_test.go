//go:build integration

package postgres_test

import (
	"os"
	"testing"
)

func TestPostgresRolloutHistory(t *testing.T) {
	if os.Getenv("CN_TEST_PG_ADAPTER_BINARY") == "" {
		t.Skip("set CN_TEST_PG_ADAPTER_BINARY to the compiled adapter tests")
	}
	ctx, admin, dsns := migratedFixture(t)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	checkAdapter(t, ctx, dsns, admin.Config().ConnString(), "^TestRolloutHistory$")
}
