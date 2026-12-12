//go:build linux && integration

package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/testkit"
)

const (
	planeTestGoose = "/root/plane-goose"
	planeTestDSN   = "/root/plane-admin.dsn"
)

func TestControlPlaneInstallLive(t *testing.T) {
	ctx, dsn, node := testkit.PostgresWithRootProcess(t)
	server, err := url.Parse(dsn)
	requireKeyTest(t, err)
	server.Host = "127.0.0.1:5432"
	const process = "/root/plane-install.test"
	requireKeyTest(t, node.InstallTestBinary(ctx, process))
	requireKeyTest(t, node.InstallGoose(ctx, planeTestGoose))
	requireKeyTest(t, node.InstallInput(ctx, []byte(server.String()), planeTestDSN))
	status, output, err := node.Run(ctx, []string{process, "-test.v", "-test.timeout=2m",
		"-test.run=^TestControlPlane(RootStaging|InstallProcess)$"}, []string{"CN_TEST_PLANE_CHILD=1"})
	requireKeyTest(t, err)
	if status != 0 || !bytes.Contains(output, []byte("--- PASS: TestControlPlaneRootStaging (")) ||
		!bytes.Contains(output, []byte("--- PASS: TestControlPlaneInstallProcess (")) {
		t.Fatalf("isolated installer status %d: %s", status, output)
	}
}

// Run as root only inside the disposable database fixture. The fixture
// supplies numeric service UIDs and stops before any systemd operation.
func TestControlPlaneInstallProcess(t *testing.T) {
	if os.Getenv("CN_TEST_PLANE_CHILD") != "1" {
		return
	}
	ctx := t.Context()
	parent, s := planeFixture(t)
	dir := filepath.Join(parent, "codename")
	s.Options.AdminFile, s.Options.Goose = planeTestDSN, planeTestGoose
	server, err := readPlaneDSN(s.Options.AdminFile)
	requireKeyTest(t, err)
	requireKeyTest(t, s.checkTarget(ctx, dir, server))
	steps := systemPlaneSteps(dir, s.Options, server, io.Discard)
	steps.configure = func(_ context.Context, state *planeState) error { return state.stage(dir, time.Now()) }
	stop := errors.New("fixture interruption")
	steps.start = func(context.Context, *planeState) error { return stop }
	database, setup := steps.database, steps.setup
	interrupt := func(step func(context.Context, *planeState) error) func(context.Context, *planeState) error {
		return func(ctx context.Context, state *planeState) error {
			if err := step(ctx, state); err != nil {
				return err
			}
			return stop
		}
	}
	resume := func(phase string) {
		t.Helper()
		if err := s.advance(ctx, dir, steps, io.Discard); !errors.Is(err, stop) {
			t.Fatalf("expected interruption at %s: %v", phase, err)
		}
		s, err = readPlaneState(dir, s.Options)
		requireKeyTest(t, err)
		if s.Phase != phase {
			t.Fatalf("expected phase %s, got %s", phase, s.Phase)
		}
		requireKeyTest(t, s.verifyFiles(dir))
	}
	steps.database = interrupt(database)
	resume("configured")
	requireKeyTest(t, s.checkTarget(ctx, dir, server))
	steps.database, steps.setup = database, interrupt(setup)
	resume("database")
	token := filepath.Join(dir, "setup-token")
	before, err := readSetupInput(token, 4096)
	requireKeyTest(t, err)
	defer clear(before)
	steps.setup = setup
	resume("setup")
	after, err := readSetupInput(token, 4096)
	requireKeyTest(t, err)
	defer clear(after)
	if !bytes.Equal(before, after) || !bytes.HasPrefix(after, []byte("cdn_st_")) {
		t.Fatal("resume replaced or lost the initial setup token")
	}
}
