//go:build integration

package postgres_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/codename-dev/codename/db/migrations"
	"github.com/codename-dev/codename/internal/cp/bootstrap"
	local "github.com/codename-dev/codename/internal/cp/local/upgrade"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/testkit"
)

// A cancelled concurrent replacement must leave the previous route index usable.
// A competing ANALYZE must not let the next attempt rename the invalid build.
func TestRouteHistoryMigrationRetry(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	dsns := provision(t, ctx, admin, dsn)
	version := migrationVersion(t, root, "_signing_route_history.sql")
	goose := os.Getenv("CN_TEST_GOOSE")
	run(t, ctx, goose, "-env", migrationEnv(t, dsns["migrator"], "codename_migrator"), "-dir", filepath.Join(root, "db/migrations"),
		"-table", "codename_migrations.goose_db_version", "up-to", strconv.FormatInt(version-1, 10))
	h := indexHarness{ctx: ctx, admin: admin, adminDSN: dsn, root: root}
	gooseDSN, err := local.GooseDSN(dsns["migrator"], "codename_migrator")
	require(t, err)
	expand := func() error { return local.ApplyMigrations(ctx, goose, gooseDSN, migrations.Files) }
	reader, blocker := h.holdReader(t, "step_signing_intents")
	defer func() { _ = reader.Rollback(ctx) }()
	done := make(chan error, 1)
	go func() { done <- expand() }()
	h.awaitMigrationWait(t, done, blocker)
	var cancelled bool
	require(t, admin.QueryRow(ctx, `SELECT coalesce(bool_and(pg_catalog.pg_cancel_backend(pid)), false)
		FROM pg_catalog.pg_stat_activity WHERE usename = 'migrator_login' AND state = 'active'
			AND $1 = ANY(pg_catalog.pg_blocking_pids(pid))`, blocker).Scan(&cancelled))
	if err := <-done; !cancelled || !errors.Is(err, execargv.ErrRun) {
		t.Fatalf("route history build did not stop: %t, %v", cancelled, err)
	}
	h.awaitMigrationIdle(t)
	require(t, reader.Commit(ctx))
	check := func(replaced bool) {
		t.Helper()
		var previous, current, valid, leftover bool
		require(t, admin.QueryRow(ctx, `SELECT to_regclass('codename.signing_edge_route_history') IS NOT NULL,
			to_regclass('codename.signing_route_history') IS NOT NULL,
			coalesce((SELECT indisvalid AND indisready FROM pg_index WHERE indexrelid = to_regclass('codename.signing_route_history')),false),
			to_regclass('codename.signing_route_history_invalid') IS NOT NULL`).Scan(&previous, &current, &valid, &leftover))
		recorded := migrationHistory(t, ctx, admin)[version]
		if previous == replaced || !current || valid != replaced || leftover || recorded > 1 || (recorded == 1) != replaced {
			t.Fatalf("replaced=%t previous=%t current=%t valid=%t leftover=%t", replaced, previous, current, valid, leftover)
		}
	}
	check(false)
	analyze, err := connect(t, ctx, dsn).Begin(ctx)
	require(t, err)
	defer func() { _ = analyze.Rollback(ctx) }()
	_, err = analyze.Exec(ctx, "ANALYZE codename.step_signing_intents")
	require(t, err)
	err = expand()
	if !errors.Is(err, execargv.ErrRun) || !strings.Contains(err.Error(), fmt.Sprintf("goose migration=%04d exit=1 reason=55P03", version)) {
		t.Fatalf("expected a classified lock conflict, got %v", err)
	}
	check(false)
	require(t, analyze.Commit(ctx))
	for range 2 {
		require(t, bootstrap.ExpandSchema(ctx, dsns["migrator"], goose))
		check(true)
	}
}
