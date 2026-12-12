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
		"admin", "postgres://admin:canary@db/a?sslmode=disable", "postgres://admin:canary@db1,db2/a?sslmode=verify-full",
		"postgres://admin:canary@db/?sslmode=verify-full", "postgres://admin:canary@db/a?sslmode=verify-full&host=db2",
		"postgres://admin:canary@db/a?sslmode=verify-full&sslmode=disable", "postgres://admin:canary@db/a?sslmode=prefer",
	} {
		if _, err := parsePlaneDSN(url); err == nil || strings.Contains(err.Error(), "canary") {
			t.Fatal("accepted unsupported DSN or printed its credentials")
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
	for _, name := range []string{"peers.env", "api/environment"} {
		for line := range strings.Lines(string(files[name].data)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
			t.Setenv(key, value)
		}
	}
	api, err := readAPIEnvironment()
	requireKeyTest(t, err)
	if api.address != s.Options.listeners().Management || api.installation != s.Options.ID || api.webhookSocket != worker.SupplyIntake.Path || api.webhookUID != s.UIDs["worker"] ||
		api.databaseFile != dir+"/db/initial/api.dsn" || os.Getenv("CODENAME_ENROLLMENT_URL") != "https://"+gateway.EnrollmentListen {
		t.Fatal("generated API settings do not match worker or gateway")
	}
}

func TestControlPlaneLogIntakePeers(t *testing.T) {
	dir, s := planeFixture(t)
	files := planeMaterials(t, dir, s)
	for _, key := range []string{"CODENAME_LOG_WORKER_UID", "CODENAME_WORKER_UID", "CODENAME_LOG_GATEWAY_UID", "CODENAME_GATEWAY_UID"} {
		t.Setenv(key, "")
	}
	for line := range strings.Lines(string(files["peers.env"].data)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		t.Setenv(key, value)
	}
	t.Setenv("CODENAME_LOG_INTAKE_SOCKET", DefaultLogIntakeSocket)
	for _, role := range []string{"gateway", "worker"} {
		name := strings.ToUpper(role) + "_UID"
		endpoint, err := logIntakeEndpoint("CODENAME_LOG_"+name, "CODENAME_"+name)
		if err != nil || endpoint == nil || endpoint.Path != DefaultLogIntakeSocket || endpoint.PeerUID != s.UIDs[role] {
			t.Fatalf("generated log intake settings for peer %s: %v, %v", role, endpoint, err)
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
