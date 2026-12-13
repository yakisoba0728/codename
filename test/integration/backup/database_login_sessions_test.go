//go:build integration && linux

package backup_test

import (
	"bufio"
	"context"
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/testkit"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

// A retired login's session that ends on its own after the rotation saw it does not fail the rotation,
// and a session that never ends still does. Stopped backends hold the rotation at the step that matters.
func TestLoginRotationEndsRetiredSessions(t *testing.T) {
	t.Run("session ends before the rotation reaches it", func(t *testing.T) {
		ctx, dsn, node, admin, logins := retiredSessionFixture(t)
		pids := retiredSessions(t, ctx, dsn, logins[0].Previous, 2)
		signalBackends(t, ctx, node, "STOP", pids...)
		t.Cleanup(func() { signalBackends(t, context.WithoutCancel(ctx), node, "CONT", pids...) })
		rotated := make(chan error, 1)
		go func() { rotated <- postgres.RotateRestoredLogins(ctx, dsn, installation, 2, logins) }()

		// The rotation has ended one session; the other ends before the rotation gets to it.
		first := awaitTerminateSignal(t, ctx, node, pids)
		for _, pid := range pids {
			if pid != first {
				signalBackends(t, ctx, node, "CONT", pid)
				endBackend(t, ctx, admin, pid)
			}
		}
		signalBackends(t, ctx, node, "CONT", first)
		must(t, <-rotated)
		for _, login := range logins {
			assertRetiredLogin(t, ctx, admin, dsn, login.Previous, "fixture-only")
			assertLogin(t, ctx, dsn, login.Login, login.Password, true)
		}
	})
	t.Run("session that never ends", func(t *testing.T) {
		ctx, dsn, node, admin, logins := retiredSessionFixture(t)
		pids := retiredSessions(t, ctx, dsn, logins[0].Previous, 1)
		signalBackends(t, ctx, node, "STOP", pids...)
		t.Cleanup(func() { signalBackends(t, context.WithoutCancel(ctx), node, "CONT", pids...) })

		deadline, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		err := postgres.RotateRestoredLogins(deadline, dsn, installation, 2, logins)
		checkLoginError(t, err, `DBA must end remaining sessions for retired database login "`+logins[0].Previous+`"`)
		signalBackends(t, ctx, node, "CONT", pids...)
		endBackend(t, ctx, admin, pids[0])
		for _, login := range logins {
			var replaced bool
			must(t, admin.QueryRow(ctx, "SELECT to_regrole($1) IS NOT NULL", login.Login).Scan(&replaced))
			if replaced {
				t.Fatalf("rotation published %s while a retired session remained", login.Login)
			}
		}
	})
}

func retiredSessionFixture(t *testing.T) (context.Context, string, testcontainers.Container, *pgx.Conn, []postgres.LoginReplacement) {
	t.Helper()
	ctx, dsn, node := testkit.PostgresContainer(t)
	admin, err := pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = admin.Close(context.WithoutCancel(ctx)) })
	installBackupSchema(t, ctx, admin)
	installRecoveryTargetsSchema(t, ctx, admin)
	logins := databaseLoginFixtures(t, ctx, admin, pgx.Identifier{admin.Config().Database}.Sanitize(), true)
	return ctx, dsn, node, admin, logins
}

// retiredSessions opens idle sessions of login and returns their backend PIDs.
func retiredSessions(t *testing.T, ctx context.Context, dsn, login string, count int) []uint32 {
	t.Helper()
	address, err := url.Parse(dsn)
	must(t, err)
	address.User = url.UserPassword(login, "fixture-only")
	pids := make([]uint32, 0, count)
	for range count {
		session, err := pgx.Connect(ctx, address.String())
		must(t, err)
		t.Cleanup(func() { _ = session.Close(context.WithoutCancel(ctx)) })
		pids = append(pids, session.PgConn().PID())
	}
	return pids
}

func signalBackends(t *testing.T, ctx context.Context, node testcontainers.Container, signal string, pids ...uint32) {
	t.Helper()
	command := "kill -" + signal
	for _, pid := range pids {
		command += " " + strconv.FormatUint(uint64(pid), 10)
	}
	// A backend that already exited is not an error here.
	_, _, err := node.Exec(ctx, []string{"sh", "-c", command + " 2>/dev/null; true"}, tcexec.WithUser("0:0"))
	must(t, err)
}

// awaitTerminateSignal returns the stopped backend that first has SIGTERM pending.
func awaitTerminateSignal(t *testing.T, ctx context.Context, node testcontainers.Container, pids []uint32) uint32 {
	t.Helper()
	const sigterm = 1 << (15 - 1)
	for {
		for _, pid := range pids {
			code, output, err := node.Exec(ctx, []string{"cat", "/proc/" + strconv.FormatUint(uint64(pid), 10) + "/status"},
				tcexec.WithUser("0:0"), tcexec.Multiplexed())
			must(t, err)
			if code != 0 {
				t.Fatalf("backend %d exited while stopped", pid)
			}
			if pendingSignals(t, output)&sigterm != 0 {
				return pid
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("the rotation never ended a retired session")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func pendingSignals(t *testing.T, status io.Reader) uint64 {
	t.Helper()
	var pending uint64
	lines := bufio.NewScanner(status)
	for lines.Scan() {
		name, value, _ := strings.Cut(lines.Text(), ":")
		if name == "SigPnd" || name == "ShdPnd" {
			mask, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64)
			must(t, err)
			pending |= mask
		}
	}
	must(t, lines.Err())
	return pending
}

func endBackend(t *testing.T, ctx context.Context, admin *pgx.Conn, pid uint32) {
	t.Helper()
	var ended bool
	must(t, admin.QueryRow(ctx, "SELECT pg_terminate_backend($1, 10000) OR NOT EXISTS (SELECT FROM pg_stat_activity WHERE pid=$1)",
		int64(pid)).Scan(&ended))
	if !ended {
		t.Fatalf("backend %d did not end", pid)
	}
}
