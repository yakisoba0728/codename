package bootstrap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/workcodec"
)

type installFixture struct {
	*enrollFixture
	dir  string
	spec map[string]any
}

func newInstallFixture(t *testing.T) *installFixture {
	t.Helper()
	base := newEnrollFixture(t)
	if err := os.Chmod(base.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	spec := base.fields()
	for _, field := range []string{"Journal", "ReturnDirectory", "Identity", "Certificate"} {
		delete(spec, field)
	}
	spec["Gateway"], spec["DockerSocket"] = "https://gateway.example.test:7443", installEngine(t, "1.57")
	spec["CAFingerprint"] = "sha256:" + spec["CAFingerprint"].(string)
	public, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	spec["SigningPublicKey"] = hex.EncodeToString(public)
	return &installFixture{enrollFixture: base, dir: base.path("private node"), spec: spec}
}

func installEngine(t *testing.T, apiVersion string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "d.sock")
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("API-Version", apiVersion)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/_ping":
			_, _ = io.WriteString(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/version"):
			_, _ = fmt.Fprintf(w, `{"Version":"fixture","ApiVersion":"%s","Os":"linux"}`, apiVersion)
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = io.WriteString(w, "[]")
		default:
			t.Errorf("unexpected engine request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	_ = server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return path
}

func (f *installFixture) args() []string {
	f.t.Helper()
	body, err := json.Marshal(f.spec, json.Deterministic(true))
	if err != nil {
		f.t.Fatal(err)
	}
	f.write("input.json", body, 0o600)
	return []string{"install", "--state-dir", f.dir, "--config", f.path("input.json")}
}

func (f *installFixture) read(name string) []byte {
	f.t.Helper()
	body, err := config.ReadPrivate(filepath.Join(f.dir, name))
	if err != nil {
		f.t.Fatalf("reading private %s: %v", name, err)
	}
	return body
}

func (f *installFixture) expect(args []string, stdin io.Reader, code int, label string) string {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 5*time.Second)
	defer cancel()
	var output bytes.Buffer
	exit := runNodeCommand(ctx, args, stdin, &output)
	if exit != code || !strings.Contains(output.String(), label) || bytes.Contains(output.Bytes(), f.authority.token) {
		f.t.Fatalf("unexpected installation result: exit %d, expected %d and %q (output %q)", exit, code, label, output.String())
	}
	return output.String()
}

func (f *installFixture) status(label string) string {
	f.t.Helper()
	before := f.served()
	var output bytes.Buffer
	if code := Run(f.t.Context(), []string{"status", "--state-dir", f.dir}, &output); code != 0 ||
		!strings.Contains(output.String(), "local status "+label+" ") || before != f.served() {
		f.t.Fatalf("status not local or incorrect: %d %q", code, output.String())
	}
	return output.String()
}

func (f *installFixture) env() {
	f.t.Helper()
	f.t.Setenv(edgeSessionConfigEnv, "")
	f.t.Setenv(sessionConfigEnv, "")
	f.t.Setenv(runtimeConfigEnv, "")
	for line := range strings.Lines(string(f.read("agent.env"))) {
		name, value, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		if !ok || !strings.HasPrefix(value, "'") || !strings.HasSuffix(value, "'") || strings.Count(value, "'") != 2 {
			f.t.Fatalf("invalid environment line %q", line)
		}
		f.t.Setenv(name, value[1:len(value)-1])
	}
}

// Interrupt once a signed poll has reached the listener. A separate status
// process must be able to inspect the receipt while the installer is waiting.
func (f *installFixture) interrupt() {
	f.t.Helper()
	waiting := make(chan struct{})
	f.authority.set(func(a *enrollmentAuthority) { a.waiting = waiting })
	ctx, cancel := context.WithTimeout(f.t.Context(), 5*time.Second)
	defer cancel()
	var output bytes.Buffer
	done := make(chan int, 1)
	args := []string{"install", "--state-dir", f.dir}
	go func() { done <- runNodeCommand(ctx, args, f.token(), &output) }()
	select {
	case <-waiting:
	case <-ctx.Done():
		f.t.Fatal("agent did not reach approval")
	}
	status := f.status("awaiting-result")
	f.expect(args, nil, 2, errNodeLock.Error())
	cancel()
	if code := <-done; code != 2 || !strings.Contains(output.String(), errEnrollmentInterrupted.Error()) {
		f.t.Fatalf("interrupted enrollment %d %q", code, output.String())
	}
	fingerprint := sha256.Sum256(f.authority.csr)
	label := fmt.Sprintf("fingerprint sha256:%x", fingerprint)
	if !strings.Contains(status, label) || !strings.Contains(status, enrollRequest) ||
		!strings.Contains(output.String(), label) || exists(filepath.Join(f.dir, "agent.env")) {
		f.t.Fatal("the approval fingerprint is absent or a pending node was activated")
	}
}

func TestNodeInstallResumesWithLocalIdentity(t *testing.T) {
	f := newInstallFixture(t)
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "prepared")
	f.status("prepared")
	if f.served() != 0 || exists(filepath.Join(f.dir, "node.key")) {
		t.Fatal("preparation contacted the CP or created a key")
	}
	for _, file := range []string{"input.json", "ca.pem"} {
		if err := os.Remove(f.path(file)); err != nil {
			t.Fatal(err)
		}
	}
	key, err := enrollmentIdentity(filepath.Join(f.dir, "node.key"))
	if err != nil {
		t.Fatal(err)
	}
	f.interrupt()
	if err := os.Remove(f.spec["DockerSocket"].(string)); err != nil {
		t.Fatal(err)
	}
	request := f.read(enrollmentStateFile)
	f.authority.set(func(a *enrollmentAuthority) { a.phase = "issued" })
	args := []string{"install", "--state-dir", f.dir}
	f.expect(args, nil, 0, "enrolled as agent "+enrollRequest)
	if begins, accepts, polls := f.authority.counts(); begins != 1 || accepts != 1 || polls != 2 ||
		!f.authority.identity.Equal(key.Public()) || !bytes.Equal(f.read(enrollmentStateFile), request) {
		t.Fatalf("unexpected enrollment replay %d/%d/%d or key replacement", begins, accepts, polls)
	}
	f.status("enrolled")
	f.assertRerun()
}

func (f *installFixture) assertRerun() {
	f.t.Helper()
	before := f.served()
	files := map[string][]byte{}
	for _, name := range []string{"node.key", "node.pem", enrollmentStateFile, "session.json", "agent.env", "install.json", "ca.pem"} {
		files[name] = f.read(name)
		if bytes.Contains(files[name], f.authority.token) {
			f.t.Fatalf("token reached %s", name)
		}
	}
	for _, name := range []string{"agent.env", "session.json", "install.json"} {
		if bytes.Contains(files[name], []byte("PRIVATE KEY")) || bytes.Contains(files[name], []byte("SealingKey")) {
			f.t.Fatalf("secret key reached %s", name)
		}
	}
	args := []string{"install", "--state-dir", f.dir}
	f.expect(args, nil, 0, "local status enrolled")
	if err := os.Remove(filepath.Join(f.dir, "agent.env")); err != nil {
		f.t.Fatal(err)
	}
	f.status("configuration-missing")
	if code := Run(f.t.Context(), args, io.Discard); code != 0 || before != f.served() {
		f.t.Fatalf("already enrolled node contacted CP or failed: %d", code)
	}
	for name, data := range files {
		if !bytes.Equal(f.read(name), data) {
			f.t.Fatalf("changed %s", name)
		}
	}
}

func TestNodeInstallConfiguresDockerLogSpool(t *testing.T) {
	for _, limit := range []int{0, WorkloadLogsOff, 65536, 67108864} {
		f := newInstallFixture(t)
		f.spec["WorkloadLogBytes"] = limit
		f.authority.phase = "issued"
		f.expect(f.args(), f.token(), 0, "enrolled as agent")
		f.env()
		var cfg runtimeRegistration
		raw := os.Getenv(runtimeConfigEnv)
		if err := json.Unmarshal([]byte(raw), &cfg, json.RejectUnknownMembers(true)); err != nil ||
			cfg.WorkloadLogs != limit || strings.Contains(raw, "workloadLogBytes") != (limit != 0) {
			t.Fatalf("unexpected installed workload log bound for %d: %d, %v", limit, cfg.WorkloadLogs, err)
		}
		f.expect(f.args(), nil, 0, "local status enrolled")
	}
}

func TestNodeInstallReconnectsWithInstalledEnvironment(t *testing.T) {
	f := newInstallFixture(t)
	gateway, hellos := f.gateway()
	f.spec["Gateway"] = gateway
	f.authority.phase = "issued"
	f.expect(f.args(), f.token(), 0, "enrolled as agent")
	f.env()
	if os.Getenv("STATE_DIRECTORY") != f.dir || os.Getenv(sessionConfigEnv) != filepath.Join(f.dir, "session.json") {
		t.Fatal("installed environment does not name the private state and session")
	}
	first := f.connect(hellos, 2)
	f.expect(f.args(), nil, 0, "local status enrolled")
	again := f.connect(hellos, 1)
	if first.JournalInstance == "" || first.JournalInstance != again.JournalInstance ||
		first.AgentId != enrollRequest || first.TargetId != enrollTarget || again.AgentId != first.AgentId ||
		again.EnrollmentGeneration != 1 || !bytes.Equal(first.JournalDigest, again.JournalDigest) {
		t.Fatal("restart lost the journal or enrolled identity")
	}
}

// The loopback gateway closes each stream after Hello so the actual workload
// session has to reconnect with its installed certificate and journal.
func (f *installFixture) gateway() (string, <-chan *workcodec.Hello) {
	f.t.Helper()
	hellos := make(chan *workcodec.Hello, 4)
	path, handler := agentwire.AgentHandler(func(ctx context.Context, stream agentwire.AgentReceiver) error {
		frame, err := stream.Receive()
		if err != nil {
			return err
		}
		hello, ok := frame.(*workcodec.Hello)
		if !ok {
			return agentwire.Denied()
		}
		select {
		case hellos <- hello:
		case <-ctx.Done():
		}
		return agentwire.Unavailable()
	})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewUnstartedServer(mux)
	roots := x509.NewCertPool()
	roots.AddCert(f.authority.root)
	server.TLS = agentwire.ServerTLS(enrollServer(f.t, f.authority), roots)
	server.EnableHTTP2 = true
	server.StartTLS()
	f.t.Cleanup(server.Close)
	return server.URL, hellos
}

func (f *installFixture) connect(hellos <-chan *workcodec.Hello, count int) *workcodec.Hello {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 8*time.Second)
	defer cancel()
	done := make(chan int, 1)
	var output bytes.Buffer
	go func() { done <- Run(ctx, []string{"--gateway", os.Getenv("CODENAME_GATEWAY")}, &output) }()
	var first *workcodec.Hello
	for range count {
		select {
		case hello := <-hellos:
			if first == nil {
				first = hello
			} else if hello.AgentId != first.AgentId || hello.JournalInstance != first.JournalInstance ||
				bytes.Equal(hello.ClientNonce, first.ClientNonce) {
				f.t.Error("reconnect lost local state or reused the session")
			}
		case code := <-done:
			f.t.Fatalf("agent exited before reconnect: %d %q", code, output.String())
		case <-ctx.Done():
			f.t.Fatal("timed out waiting for agent hello")
		}
	}
	cancel()
	if code := <-done; code != 0 {
		f.t.Fatalf("agent failed: %d %q", code, output.String())
	}
	return first
}

func TestNodeInstallConnectorUsesEnrollmentFile(t *testing.T) {
	f := newInstallFixture(t)
	f.authority.role, f.authority.phase = agentwire.ClusterConnector, "issued"
	f.spec["Role"] = clusterConnector
	delete(f.spec, "DockerSocket")
	f.spec["Kubernetes"] = map[string]any{
		"serviceAccount": map[string]string{"server": "https://kubernetes.default.svc", "caFile": "/kubernetes/ca.crt", "tokenFile": "/kubernetes/token"},
		"routing": map[string]string{
			"Namespace": "workloads", "Profile": "gateway", "Class": "gateway-class", "Controller": "example.test/gateway",
			"gatewayName": "local", "gatewayNamespace": "workloads", "gatewayListener": "https", "listener": "https", "TLSSecret": "tls",
		},
	}
	f.spec["WorkloadLogBytes"] = 65536
	f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
	delete(f.spec, "WorkloadLogBytes")
	routing := f.spec["Kubernetes"].(map[string]any)["routing"].(map[string]string)
	routing["Controller"] = "example.test/can't-quote"
	f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
	if exists(filepath.Join(f.dir, "install.json")) || f.served() != 0 {
		t.Fatal("unusable environment pinned the configuration or spent a token")
	}
	routing["Controller"] = "example.test/gateway"
	f.expect(f.args(), f.token(), 0, "local status enrolled")
	f.env()
	var registration runtimeRegistration
	if os.Getenv(sessionConfigEnv) != "" || json.Unmarshal([]byte(os.Getenv(runtimeConfigEnv)), &registration, json.RejectUnknownMembers(true)) != nil ||
		registration.EnrollmentFile != filepath.Join(f.dir, "session.json") || registration.loadEnrollment() != nil ||
		registration.AgentID.String() != enrollRequest || registration.Kubernetes.ServiceAccount.TokenFile != "/kubernetes/token" ||
		registration.Session == nil || registration.Session.ReturnDirectory != f.dir || registration.JournalPath != filepath.Join(f.dir, "journal.db") {
		t.Fatal("connector cannot bind the generated registration")
	}
	f.assertRerun()
}

func TestNodeInstallPreservesLocalState(t *testing.T) {
	f := newInstallFixture(t)
	f.authority.phase = "issued"
	f.expect(f.args(), f.token(), 0, "local status enrolled")
	before := f.served()
	agent := []string{"install", "--state-dir", f.dir}
	key, session := f.read("node.key"), f.read("session.json")
	for _, field := range []string{"InstallationID", "OrganizationID", "TargetID", "SigningPublicKey", "Gateway"} {
		prev := f.spec[field]
		switch field {
		case "Gateway":
			f.spec[field] = "https://another.test"
		case "SigningPublicKey":
			f.spec[field] = strings.Repeat("a", 64)
		default:
			f.spec[field] = enrollChallenge
		}
		f.expect(f.args(), f.token(), 2, errNodeState.Error())
		f.spec[field] = prev
	}
	for _, file := range []string{"agent.env", "install.json", "node.pem", "ca.pem", enrollmentStateFile, "session.json", "node.key"} {
		original := f.read(file)
		path := filepath.Join(f.dir, file)
		if err := os.WriteFile(path, []byte("operator-owned"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.expect(agent, f.token(), 2, errNodeState.Error())
		if string(f.read(file)) != "operator-owned" {
			t.Fatalf("replaced %s", file)
		}
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if f.served() != before || !bytes.Equal(key, f.read("node.key")) || !bytes.Equal(session, f.read("session.json")) {
		t.Fatal("a conflicting install contacted enrollment or replaced identity or configuration")
	}
}

func TestNodeInstallStopsBeforeUseOfInvalidInputs(t *testing.T) {
	f := newInstallFixture(t)
	f.expect([]string{"install", "--help"}, nil, 0, nodeUsage)
	f.expect(append(f.args(), "--json"), nil, 2, nodeUsage)
	f.expect([]string{"install", "--state-dir", "relative"}, nil, 2, nodeUsage)
	f.expect([]string{"install", "--state-dir", f.dir}, nil, 2, "requires --config FILE")
	f.expect(append(f.args(), "--token", string(f.authority.token)), nil, 2, nodeUsage)
	f.expect([]string{"status", "--state-dir", f.dir}, nil, 2, errNodeState.Error())
	if exists(f.dir) {
		t.Fatal("invalid command or status created the node directory")
	}
	for field, bad := range map[string]string{
		"Token": string(f.authority.token), "CAFingerprint": strings.Repeat("a", 64), "SigningPublicKey": "bad",
		"Gateway": "http://gateway.test", "EnrollmentAddress": "https://host.test/not-origin", "Role": "builder",
		"DockerSocket": "../socket", "TargetID": "bad", "AgentID": enrollTarget,
	} {
		prev, ok := f.spec[field]
		f.spec[field] = bad
		f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
		if ok {
			f.spec[field] = prev
		} else {
			delete(f.spec, field)
		}
	}
	for _, limit := range []int{-2, 65535, 67108865} {
		f.spec["WorkloadLogBytes"] = limit
		f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
	}
	delete(f.spec, "WorkloadLogBytes")
	f.spec["DockerSocket"] = f.path("ca.pem")
	f.expect(f.args(), f.token(), 2, errNodeSocket.Error())
	f.spec["DockerSocket"] = installEngine(t, "1.56")
	f.expect(f.args(), f.token(), 2, errNodeEngine.Error())
	if f.served() != 0 || exists(filepath.Join(f.dir, "install.json")) {
		t.Fatal("invalid configuration used a token or persisted state")
	}
}

func TestNodeInstallPreservesUnmanagedSession(t *testing.T) {
	f := newInstallFixture(t)
	if err := os.Mkdir(f.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.dir, "session.json")
	if err := os.WriteFile(path, []byte("existing configuration"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.expect(f.args(), f.token(), 2, errNodeState.Error())
	if f.served() != 0 || string(f.read("session.json")) != "existing configuration" || exists(filepath.Join(f.dir, "node.key")) {
		t.Fatal("unmanaged session was adopted")
	}
}

func TestNodeStatusFollowsCommittedReturnWithoutMaterializingIt(t *testing.T) {
	f := newInstallFixture(t)
	f.authority.phase = "issued"
	f.expect(f.args(), f.token(), 0, "local status enrolled")
	chain := func(generation int, expires time.Time) []byte {
		leaf := f.authority.leaf(f.authority.identity, enrollRequest, generation, expires)
		return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf}),
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.authority.root.Raw})...)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "node.pem"), chain(1, time.Now().Add(-time.Second)), 0o600); err != nil {
		t.Fatal(err)
	}
	env := f.read("agent.env")
	if err := os.Remove(filepath.Join(f.dir, "agent.env")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.status("return-required"), "environment missing") || f.statusJSON("return-required")["environment"] != nil {
		t.Fatal("missing environment concealed an expired certificate")
	}
	before := f.served()
	f.expect([]string{"install", "--state-dir", f.dir}, nil, 0, "local status return-required")
	if !bytes.Equal(env, f.read("agent.env")) || f.served() != before {
		t.Fatal("expired session did not recover its environment locally")
	}
	committed := returnedCredential{EnrollmentGeneration: 2, SealingKey: bytes.Repeat([]byte{1}, 32),
		Certificate: chain(2, time.Now().Add(time.Hour))}
	if err := writeReturnState(filepath.Join(f.dir, "current.json"), committed); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.dir, enrollmentStateFile)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.status("enrolled"), "generation=2") || exists(filepath.Join(f.dir, "node-2.pem")) {
		t.Fatal("status changed the returned identity or reported a stale generation")
	}
	if err := os.Remove(filepath.Join(f.dir, "agent.env")); err != nil {
		t.Fatal(err)
	}
	if report := f.statusJSON("configuration-missing"); report["generation"] != float64(2) {
		t.Fatal("missing environment concealed the committed generation")
	}
	f.expect(f.args(), nil, 0, "generation=2")
	if before != f.served() || exists(filepath.Join(f.dir, enrollmentStateFile)) ||
		exists(filepath.Join(f.dir, "node-2.pem")) || !bytes.Equal(env, f.read("agent.env")) {
		t.Fatal("environment recovery re-enrolled or changed the returned identity")
	}
}

func TestNodeInstallResumesAfterPublishingCertificate(t *testing.T) {
	f := newInstallFixture(t)
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "prepared")
	f.interrupt()

	// A crash after publishing the certificate leaves the receipt intact
	// and the session without an agent ID. A repeated poll gets the same chain.
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	leaf := f.authority.leaf(f.authority.identity, enrollRequest, 1, expires)
	f.authority.set(func(a *enrollmentAuthority) {
		a.phase = "issued"
		a.tamper = func(result *agentwire.EnrollmentResult, _ *enrollmentAuthority) {
			result.CertificateChainDer[0] = leaf
			result.CertificateExpiresAt = agentwire.Timestamp(expires)
		}
	})
	path := filepath.Join(f.dir, "node.pem")
	if err := os.WriteFile(path, []byte("different certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"install", "--state-dir", f.dir}
	f.expect(args, nil, 2, "E-AGENT-001")
	if string(f.read("node.pem")) != "different certificate" || exists(filepath.Join(f.dir, "agent.env")) {
		t.Fatal("installed over an unrelated certificate")
	}
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf}), f.read("ca.pem")...)
	if err := os.WriteFile(path, chain, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f.expect(args, nil, 0, "local status enrolled")
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("replayed poll replaced the existing certificate")
	}
}
