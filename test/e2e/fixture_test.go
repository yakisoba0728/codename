//go:build linux && integration

package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/signal"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/testkit"
)

func fixtureDir(t *testing.T) string {
	t.Helper()
	path := os.Getenv("CN_E2E_FIXTURE")
	if path == "" {
		t.Skip("process fixture: started by make test-perf-edge")
	}
	return path
}

func fixtureContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := signal.NotifyContext(t.Context(), testkit.TerminationSignal, os.Interrupt)
	t.Cleanup(cancel)
	return ctx
}

// require fails the test on err. The error is shown redacted: an error can quote what it failed to read.
func require(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(redacted(err.Error()))
	}
}

func readCommands(t *testing.T, handle func([]byte) any) {
	t.Helper()
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		require(t, encoder.Encode(handle(scanner.Bytes())))
	}
	require(t, scanner.Err())
}

func probeClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
