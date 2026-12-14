package bootstrap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/pki"
	local "github.com/codename-dev/codename/internal/cp/local/install"
	"github.com/codename-dev/codename/internal/platform/work"
)

func planeFixture(t *testing.T) (string, planeState) {
	t.Helper()
	dir := t.TempDir()
	requireKeyTest(t, os.Chmod(dir, 0o755))
	return dir, planeState{
		Options: planeOptions{ID: work.ID{1}, Isolation: "evaluation", GatewayIP: "10.1.2.3", AdminFile: "/root/admin.dsn", Goose: "/usr/local/libexec/codename/goose"},
		UIDs:    local.UIDs{"api": 21001, "gateway": 21002, "signer": 21003, "worker": 21004},
		Expires: time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second),
	}
}

func TestControlPlanePlanOfflineAndInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "admin.dsn")
	requireKeyTest(t, os.WriteFile(dsn, []byte("postgres://private-canary@localhost/db"), 0o400))
	base := []string{"install", "control-plane", "plan", "--installation", "00000000-0000-4000-8000-000000000001", "--database-admin-dsn-file", dsn}
	var out, stderr bytes.Buffer
	code := RunWithOutput(t.Context(), base, &out, &stderr)
	if code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "standard") || !strings.Contains(out.String(), "127.0.0.1:7400") ||
		!strings.Contains(out.String(), "127.0.0.1:7444") || strings.Contains(out.String(), "private-canary") {
		t.Fatalf("offline plan %d %s %s", code, out.String(), stderr.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("offline plan wrote files")
	}
	for _, extra := range [][]string{
		{"--gateway-ip", "0.0.0.0"}, {"--gateway-ip", "8.8.8.8"}, {"--gateway-ip", "10.0.0.1\nBAD=1"},
		{"--isolation", "production"}, {"--installation", work.ID{}.String()}, {"--database-admin-dsn-file", "relative"},
		{"--goose", "/etc/codename/tool"}, {"--database-admin-dsn-file", "/tmp/../tmp/secret"}, {"--unknown", "private-canary"},
	} {
		out.Reset()
		stderr.Reset()
		if RunWithOutput(t.Context(), append(slices.Clone(base), extra...), &out, &stderr) != 2 || out.Len() != 0 || strings.Contains(stderr.String(), "private-canary") {
			t.Errorf("accepted invalid options or echoed input for %s", extra[0])
		}
	}
	if localRoot() {
		return
	}
	for _, step := range []string{"preflight", "apply"} {
		base[2] = step
		stderr.Reset()
		if RunWithOutput(t.Context(), base, &out, &stderr) != 2 || !strings.Contains(stderr.String(), "root") {
			t.Errorf("%s did not require root", step)
		}
	}
}

func TestControlPlaneDSN(t *testing.T) {
	for _, url := range []string{"postgres://admin@127.0.0.1/db?sslmode=disable", "postgresql://admin@postgres.internal/db?sslmode=verify-full&sslrootcert=/etc/ca.pem"} {
		if _, err := parsePlaneDSN(url); err != nil {
			t.Fatal(err)
		}
	}
	for _, url := range []string{
		"postgres://admin:canary@db/a?sslmode=verify-full&sslrootcert=ca.pem",
		"postgres://admin:canary@db/a?sslmode=verify-full&sslrootcert=%2Froot%2Fca.pem",
		"postgres://admin:canary@db/a?sslmode=verify-full&sslrootcert=/var/tmp/ca.pem",
		"postgres://admin:canary@db/a?sslmode=verify-full&sslrootcert=/etc/../tmp/ca.pem",
		"admin", "postgres://admin:canary@db/a?sslmode=disable", "postgres://admin:canary@db1,db2/a?sslmode=verify-full",
		"postgres://admin:canary@db/?sslmode=verify-full", "postgres://admin:canary@db/a?sslmode=verify-full&host=db2",
		"postgres://admin:canary@db/a?sslmode=verify-full&sslmode=disable", "postgres://admin:canary@db/a?sslmode=prefer",
	} {
		if _, err := parsePlaneDSN(url); err == nil || strings.Contains(err.Error(), "canary") {
			t.Fatal("accepted unsupported DSN or printed its credentials")
		}
	}
}

func TestControlPlaneHelpOffline(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"plan", "-h"}, {"preflight", "--help"}, {"apply", "--help"}} {
		var out, stderr bytes.Buffer
		if runControlPlane(t.Context(), args, &out, &stderr) != 0 || out.String() != controlPlaneUsage+"\n" || stderr.Len() != 0 {
			t.Errorf("unexpected help for %v: %q, %q", args, out.String(), stderr.String())
		}
	}
}

func planeMaterials(t *testing.T, dir string, s planeState) map[string]planeFile {
	t.Helper()
	config, err := s.roleFiles(dir)
	requireKeyTest(t, err)
	keys, err := s.trustFiles(time.Now())
	requireKeyTest(t, err)
	files := map[string]planeFile{}
	for _, file := range append(config, keys...) {
		if _, exists := files[file.name]; exists {
			t.Fatalf("duplicate %s", file.name)
		}
		files[file.name] = file
		if role, _, nested := strings.Cut(file.name, "/"); nested && (file.uid != int(s.UIDs[role]) || file.mode != 0o400) {
			t.Fatalf("wrong owner or mode %s", file.name)
		}
	}
	return files
}

func TestControlPlaneGeneratedRoleContracts(t *testing.T) {
	dir, s := planeFixture(t)
	files := planeMaterials(t, dir, s)
	var db recoveryDatabaseConfig
	requireKeyTest(t, json.Unmarshal(files[planeLogins].data, &db, json.RejectUnknownMembers(true)))
	if !db.valid() || db.DSNFile != s.Options.AdminFile || db.Directory != dir+"/db" || files[planeLogins].mode != 0o400 {
		t.Fatal("invalid DB login inventory")
	}
	configs := map[string]productConfig{}
	for _, role := range []string{"worker", "gateway", "signer"} {
		var cfg productConfig
		requireKeyTest(t, json.Unmarshal(files[role+"/server.json"].data, &cfg, json.RejectUnknownMembers(true)))
		if cfg.Installation != s.Options.ID || cfg.DatabaseDSNFile != dir+"/db/initial/"+role+".dsn" || db.Roles[role].UID != int(s.UIDs[role]) {
			t.Fatalf("role %s does not match inventory", role)
		}
		configs[role] = cfg
	}
	signer, worker, gateway := configs["signer"], configs["worker"], configs["gateway"]
	if !worker.ReleaseRollouts || worker.WorkerPrincipal == (work.ID{}) || worker.WorkerSocket.Path != signer.WorkerSocket.Path ||
		worker.WorkerSocket.PeerUID != s.UIDs["signer"] || signer.WorkerSocket.PeerUID != s.UIDs["worker"] ||
		gateway.GatewaySocket.Path != signer.GatewaySocket.Path || gateway.GatewaySocket.PeerUID != s.UIDs["signer"] ||
		signer.GatewaySocket.PeerUID != s.UIDs["gateway"] || gateway.EdgeRelay.Path != worker.EdgeRelay.Path || gateway.Listen != "10.1.2.3:7443" {
		t.Fatal("mismatched IPC or listeners")
	}
	for key, value := range planeUnitEnvironment(t, files, "api") {
		t.Setenv(key, value)
	}
	api, err := readAPIEnvironment()
	requireKeyTest(t, err)
	if api.address != s.Options.listeners().Management || api.installation != s.Options.ID || api.webhookSocket != worker.SupplyIntake.Path || api.webhookUID != s.UIDs["worker"] ||
		api.databaseFile != dir+"/db/initial/api.dsn" || os.Getenv("CODENAME_ENROLLMENT_URL") != "https://"+gateway.EnrollmentListen {
		t.Fatal("generated API settings do not match worker or gateway")
	}
}

// Read the literal assignments used by our packaged units so a missing
// EnvironmentFile or socket setting cannot be hidden by the test fixture.
func planeUnitEnvironment(t *testing.T, files map[string]planeFile, role string) map[string]string {
	t.Helper()
	roles, err := os.OpenRoot("../../../deploy/roles")
	requireKeyTest(t, err)
	defer func() { _ = roles.Close() }()
	env := make(map[string]string)
	for _, unit := range []string{"codename-server@.service", "codename-server@" + role + ".service.d/sockets.conf"} {
		body, err := roles.ReadFile(unit)
		requireKeyTest(t, err)
		for raw := range strings.Lines(string(body)) {
			line := strings.TrimSpace(raw)
			if entry, ok := strings.CutPrefix(line, "Environment="); ok {
				addPlaneAssignments(t, env, entry)
			}
			if path, ok := strings.CutPrefix(line, "EnvironmentFile="); ok {
				name := strings.TrimPrefix(strings.TrimPrefix(path, "-"), "/etc/codename/")
				file, exists := files[name]
				if !exists {
					t.Fatalf("%s references missing %s", unit, name)
				}
				addPlaneAssignments(t, env, string(file.data))
			}
		}
	}
	return env
}

func addPlaneAssignments(t *testing.T, env map[string]string, data string) {
	t.Helper()
	for line := range strings.Lines(data) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || key == "" {
			t.Fatal("invalid environment entry")
		}
		env[key] = value
	}
}

func TestControlPlaneSystemdPeers(t *testing.T) {
	dir, s := planeFixture(t)
	files := planeMaterials(t, dir, s)
	api := planeUnitEnvironment(t, files, "api")
	signer := planeUnitEnvironment(t, files, "signer")
	worker := planeUnitEnvironment(t, files, "worker")
	gateway := planeUnitEnvironment(t, files, "gateway")
	uid := func(role string) string { return strconv.Itoa(int(s.UIDs[role])) }
	if signer[roleConfigEnv] != dir+"/signer/server.json" {
		t.Fatal("edge socket would select standalone signer and disable enrollment")
	}
	if signer[transitionSignerSocket] != "/run/codename/transition/review.sock" || api[transitionSignerSocket] != signer[transitionSignerSocket] ||
		api["CODENAME_TRANSITION_SIGNER_UID"] != uid("signer") || signer["CODENAME_TRANSITION_SIGNER_API_UID"] != uid("api") {
		t.Fatal("missing transition review or held retry peer")
	}
	if signer[edgeSignerSocketEnv] != "/run/codename/sign/edge.sock" || worker[edgeSignerSocketEnv] != signer[edgeSignerSocketEnv] ||
		worker["CODENAME_EDGE_SIGNER_UID"] != uid("signer") || signer["CODENAME_EDGE_SIGNER_WORKER_UID"] != uid("worker") {
		t.Fatal("missing dedicated edge signing peer")
	}
	if worker["CODENAME_LOG_INTAKE_SOCKET"] != DefaultLogIntakeSocket || gateway["CODENAME_LOG_INTAKE_SOCKET"] != DefaultLogIntakeSocket ||
		worker["CODENAME_GATEWAY_UID"] != uid("gateway") || gateway["CODENAME_WORKER_UID"] != uid("worker") {
		t.Fatal("missing log intake peer")
	}
	if os.Geteuid() == 0 {
		return // Runtime endpoints require a non-root process.
	}
	for role, env := range map[string]map[string]string{"worker": worker, "gateway": gateway, "signer": signer, "api": api} {
		t.Run(role, func(t *testing.T) {
			checkPlaneRoleEnvironment(t, role, files, env)
		})
	}
}

func checkPlaneRoleEnvironment(t *testing.T, role string, files map[string]planeFile, env map[string]string) {
	t.Helper()
	for _, entry := range os.Environ() {
		if key, _, _ := strings.Cut(entry, "="); strings.HasPrefix(key, "CODENAME_") {
			t.Setenv(key, "")
		}
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
	switch role {
	case "worker":
		var cfg productConfig
		requireKeyTest(t, json.Unmarshal(files["worker/server.json"].data, &cfg, json.RejectUnknownMembers(true)))
		runtime, _, err := cfg.configuredProductWorker("fixture")
		if err != nil || runtime.edgeSigner == nil || runtime.EdgeRelay == nil || runtime.RouteCompletion == nil || runtime.LogIntake == nil {
			t.Fatalf("incomplete product worker: %v", err)
		}
	case "signer":
		endpoints, err := readSignerEndpoints()
		if err != nil || endpoints.edge == nil || endpoints.transition == nil {
			t.Fatalf("incomplete product signer: %v", err)
		}
	case "gateway":
		if endpoint, err := logIntakeEndpoint("CODENAME_LOG_WORKER_UID", "CODENAME_WORKER_UID"); err != nil || endpoint == nil {
			t.Fatalf("incomplete gateway: %v", err)
		}
	case "api":
		if endpoint, err := routeRoleEndpoint(transitionSignerSocket, "CODENAME_TRANSITION_SIGNER_UID"); err != nil || endpoint == nil {
			t.Fatalf("incomplete API: %v", err)
		}
	}
}

func TestControlPlaneTrustMaterial(t *testing.T) {
	dir, s := planeFixture(t)
	files := planeMaterials(t, dir, s)
	body := func(name string) []byte { return files[name].data }
	ca, _ := pem.Decode(body("ca.pem"))
	if ca == nil {
		t.Fatal("missing node CA")
	}
	_, err := pki.New(ca.Bytes, ed25519.NewKeyFromSeed(body("signer/node-ca.seed")))
	requireKeyTest(t, err)
	if !bytes.Equal(body("api/node-ca.pem"), body("ca.pem")) || !bytes.Equal(body("api/identity.key"), body("identity.key")) ||
		!bytes.Equal(body("api/enrollment-token.key"), body("signer/enrollment-token.key")) || bytes.Equal(body("api/identity.key"), body("api/enrollment-token.key")) ||
		!bytes.Equal(ed25519.NewKeyFromSeed(body("signer/work.seed")).Public().(ed25519.PublicKey), body("work.pub")) ||
		bytes.Equal(body("signer/work.seed"), body("signer/node-ca.seed")) {
		t.Fatal("inconsistent or reused key material")
	}
	for _, test := range []struct{ role, ip, root string }{{"gateway", s.Options.GatewayIP, "ca.pem"}, {"api", "127.0.0.1", "management-ca.pem"}} {
		pair, err := tls.X509KeyPair(body(test.role+"/tls.crt"), body(test.role+"/tls.key"))
		requireKeyTest(t, err)
		pool := x509.NewCertPool()
		block, _ := pem.Decode(body(test.root))
		cert, err := x509.ParseCertificate(block.Bytes)
		requireKeyTest(t, err)
		if !cert.IsCA || bytes.Equal(cert.Raw, pair.Certificate[0]) {
			t.Fatal("client requires a CA distinct from the server key")
		}
		pool.AddCert(cert)
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		requireKeyTest(t, err)
		_, err = leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: test.ip})
		requireKeyTest(t, err)
		if !leaf.NotAfter.Equal(s.Expires) {
			t.Fatal("wrong expiration")
		}
	}
}

func TestControlPlaneResumeEachStep(t *testing.T) {
	for _, stop := range []string{"database", "setup", "running"} {
		t.Run(stop, func(t *testing.T) {
			testPlaneResume(t, stop)
		})
	}
}

func TestControlPlaneResumeAfterDatabaseDoesNotNeedProvisioningFiles(t *testing.T) {
	dir, s := planeFixture(t)
	s.Options.AdminFile = filepath.Join(dir, "removed.dsn")
	s.Options.Goose = filepath.Join(dir, "removed-goose")
	for _, phase := range []string{"database", "setup", "running"} {
		s.Phase = phase
		if server, err := s.preflightDatabase(t.Context(), dir); err != nil || server != nil {
			t.Fatalf("%s required provisioning inputs after migration: %v", phase, err)
		}
	}
}

func TestControlPlaneFilePreservation(t *testing.T) {
	dir, s := planeFixture(t)
	if _, err := readPlaneState(dir, s.Options); err == nil {
		t.Fatal("accepted unmanaged configuration directory")
	}
	materials := planeMaterials(t, dir, s)
	// Use the current user for the isolated filesystem fixture. Production UIDs
	// are tested before remapping by TestControlPlaneGeneratedRoleContracts.
	var files []planeFile
	for _, f := range materials {
		f.uid = os.Geteuid()
		files = append(files, f)
	}
	for role := range s.UIDs {
		s.UIDs[role] = uint32(os.Geteuid())
	}
	requireKeyTest(t, s.writeFiles(dir, files))
	requireKeyTest(t, s.verifyFiles(dir))
	path := filepath.Join(dir, "worker/server.json")
	requireKeyTest(t, os.Chmod(path, 0o600))
	if s.verifyFiles(dir) == nil {
		t.Fatal("accepted changed permissions")
	}
	requireKeyTest(t, os.WriteFile(path, []byte("operator edit"), 0o400))
	requireKeyTest(t, os.Chmod(path, 0o400))
	if s.verifyFiles(dir) == nil {
		t.Fatal("accepted changed content")
	}
	root, err := os.OpenRoot(dir)
	requireKeyTest(t, err)
	defer func() { _ = root.Close() }()
	body, err := root.ReadFile("worker/server.json")
	if err != nil || string(body) != "operator edit" {
		t.Fatal("replaced operator settings")
	}
	requireKeyTest(t, os.Remove(path))
	requireKeyTest(t, os.Symlink(filepath.Join(dir, "api/environment"), path))
	if s.verifyFiles(dir) == nil {
		t.Fatal("accepted linked settings")
	}
}

func TestControlPlanePreservesPublishedSetupToken(t *testing.T) {
	dir, s := planeFixture(t)
	path := filepath.Join(dir, "setup-token")
	requireKeyTest(t, os.WriteFile(path, []byte("cdn_st_fixture"), 0o600))
	requireKeyTest(t, s.initialize(t.Context(), dir))
	root, err := os.OpenRoot(dir)
	requireKeyTest(t, err)
	defer func() { _ = root.Close() }()
	if body, err := root.ReadFile("setup-token"); err != nil || string(body) != "cdn_st_fixture" {
		t.Fatal("overwrote published token")
	}
	requireKeyTest(t, os.Chmod(path, 0o644))
	if err := s.initialize(t.Context(), dir); !errors.Is(err, errSetupFile) {
		t.Fatal("accepted unprotected token")
	}
}

func testPlaneResume(t *testing.T, stop string) {
	t.Helper()
	dir, s := planeFixture(t)
	trace := []string{}
	injected := errors.New("interrupted")
	stage := func(phase string) func(context.Context, *planeState) error {
		return func(_ context.Context, s *planeState) error {
			trace = append(trace, phase)
			if phase == stop {
				stop = ""
				return injected
			}
			if phase == "configured" {
				s.Files = map[string]planeDigest{"test": {}}
				s.Phase = phase
				return s.save(dir)
			}
			return nil
		}
	}
	steps := planeSteps{stage("configured"), stage("database"), stage("setup"), stage("running")}
	order := []string{"configured", "database", "setup", "running"}
	expected := slices.Insert(order, slices.Index(order, stop), stop)
	if err := s.advance(t.Context(), dir, steps, io.Discard); !errors.Is(err, injected) {
		t.Fatal("step failure did not stop installation")
	}
	saved, err := readPlaneState(dir, s.Options)
	requireKeyTest(t, err)
	requireKeyTest(t, saved.advance(t.Context(), dir, steps, io.Discard))
	done, err := readPlaneState(dir, s.Options)
	requireKeyTest(t, err)
	requireKeyTest(t, done.advance(t.Context(), dir, steps, io.Discard))
	if done.Phase != "running" || !slices.Equal(trace, expected) {
		t.Fatalf("unexpected step history %v", trace)
	}
	s.Options.GatewayIP = "10.1.2.4"
	if _, err := readPlaneState(dir, s.Options); err == nil {
		t.Fatal("reused with changed options")
	}
}

func TestControlPlaneStopsBeforeChangingTargetOrOnCancel(t *testing.T) {
	dir, s := planeFixture(t)
	s.Phase = "configured"
	server, err := parsePlaneDSN("postgres://admin:canary@127.0.0.1/other?sslmode=disable")
	requireKeyTest(t, err)
	if err := s.checkTarget(t.Context(), dir, server); err == nil || !strings.Contains(err.Error(), "target changed") || strings.Contains(err.Error(), "canary") {
		t.Fatal("did not stop on a changed database")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.advance(ctx, dir, planeSteps{}, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal("continued after cancellation")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("changed staged files after cancellation")
	}
}

func TestControlPlaneRecordsExactCredentialFile(t *testing.T) {
	dir, _ := planeFixture(t)
	root, err := os.OpenRoot(dir)
	requireKeyTest(t, err)
	defer func() { _ = root.Close() }()
	requireKeyTest(t, writeDatabaseCredential(root, "runner.dsn", os.Geteuid(), "fixture"))
	digest, err := readPlaneDigest(filepath.Join(dir, "runner.dsn"), 0o600, os.Geteuid())
	requireKeyTest(t, err)
	state := planeState{Files: map[string]planeDigest{"runner.dsn": digest}}
	requireKeyTest(t, state.verifyFiles(dir))
	requireKeyTest(t, root.WriteFile("runner.dsn", []byte("fixture"), 0o600))
	if state.verifyFiles(dir) == nil {
		t.Fatal("ignored a byte change in a recorded credential")
	}
}

func TestControlPlaneRootStaging(t *testing.T) {
	if !localRoot() {
		t.Skip("requires an isolated root test runner for distinct role ownership")
	}
	parent, s := planeFixture(t)
	dir := filepath.Join(parent, "codename")
	requireKeyTest(t, s.stage(dir, time.Now()))
	saved, err := readPlaneState(dir, s.Options)
	requireKeyTest(t, err)
	requireKeyTest(t, saved.verifyFiles(dir))
	storage := secretKeyFilesIn(dir, int(s.UIDs["api"]), int(s.UIDs["worker"]))
	requireKeyTest(t, storage.Check())
	master, err := readSecretKeyFile(storage.Master, storage.WorkerUID, masterKeyLimit)
	requireKeyTest(t, err)
	defer clear(master)
	copy, err := readSecretKeyFile(filepath.Join(dir, planeKit), 0, masterKeyLimit)
	requireKeyTest(t, err)
	defer clear(copy)
	if !bytes.Equal(master, copy) {
		t.Fatal("invalid recovery copy")
	}
	if err := s.stage(dir, time.Now()); err == nil {
		t.Fatal("replaced already staged material")
	}
	requireKeyTest(t, saved.verifyFiles(dir))
}

func TestControlPlaneStopResumesOnlyRecordedInstallation(t *testing.T) {
	dir, s := planeFixture(t)
	s.Phase = "running"
	s.Files = map[string]planeDigest{"api/environment": {}}
	requireKeyTest(t, s.save(dir))
	if _, err := installedForRemoval(dir, s.Options.ID); err == nil {
		t.Fatal("legacy installation adopted")
	}
	s.ManagedBoot = true
	requireKeyTest(t, s.save(dir))
	if _, err := installedForRemoval(dir, work.ID{2}); err == nil {
		t.Fatal("unrelated installation accepted")
	}
	calls := 0
	stop := func(context.Context, io.Writer) error {
		calls++
		current, err := installedForRemoval(dir, s.Options.ID)
		if err != nil || current.Phase != "stopping" {
			t.Fatalf("missing checkpoint: %s, %v", current.Phase, err)
		}
		if calls == 1 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	if err := s.stopServices(t.Context(), dir, io.Discard, stop); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("lost failure: %v", err)
	}
	current, err := installedForRemoval(dir, s.Options.ID)
	requireKeyTest(t, err)
	requireKeyTest(t, current.stopServices(t.Context(), dir, io.Discard, stop))
	current, err = installedForRemoval(dir, s.Options.ID)
	requireKeyTest(t, err)
	if current.Phase != "stopped" || calls != 2 {
		t.Fatalf("unexpected phase %s after %d stops", current.Phase, calls)
	}
	started := false
	steps := planeSteps{start: func(context.Context, *planeState) error { started = true; return nil }}
	requireKeyTest(t, current.advance(t.Context(), dir, steps, io.Discard))
	if !started || current.Phase != "running" {
		t.Fatal("installation did not resume at service start")
	}
}
