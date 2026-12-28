//go:build unix

package bootstrap

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	nodeInstallation = "00000000-0000-4000-8000-000000000046"
	nodePlacement    = `{"metadata":{"uid":"` + placementID + `","org":"` + org + `"},"spec":{"serverRef":"` + nodeID + `","runtime":"docker"},"status":{"phase":"Unknown"}}`
)

func nodeConfigArgs(t *testing.T, dir string) []string {
	t.Helper()
	key := putFile(t, dir, "work.pub", strings.Repeat("P", 32), 0o600)
	return []string{"token", "create", "--org-id", org, "--kind", "enrollment", "--target-id", nodeID,
		"--ttl", "10m", "--credential-file", filepath.Join(dir, "token"), "--node-config-file", filepath.Join(dir, "node.json"),
		"--installation-id", nodeInstallation, "--trust-generation", "7", "--signing-public-key-file", key,
		"--non-interactive", "--totp-stdin"}
}

func (a *enrollmentAPI) nodeConfigLogin(targets string, modify func(string) string) *firstLogin {
	a.t.Helper()
	return fleetLogin(a.t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == nodePath+"/targets" {
			if r.URL.Query().Get("runtime") != "docker" {
				a.t.Error("missing Docker filter")
			}
			switch r.URL.Query().Get("pageToken") {
			case "":
				_, _ = io.WriteString(w, `{"items":[],"nextPageToken":"cursor_2"}`)
			case "cursor_2":
				_, _ = fmt.Fprintf(w, `{"items":[%s]}`, targets)
			default:
				a.t.Error("unexpected target cursor")
			}
			return
		}
		if modify != nil && r.URL.Path == nodePath+"/tokens" {
			reply := httptest.NewRecorder()
			a.ServeHTTP(reply, r)
			w.WriteHeader(reply.Code)
			_, _ = io.WriteString(w, modify(reply.Body.String()))
			return
		}
		a.ServeHTTP(w, r)
	})
}

func TestNodeConfigFromEnrollment(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.nodeConfigLogin(nodePlacement, nil)
	dir := configDirectory(t)
	args := nodeConfigArgs(t, dir)
	issued := f.run(0, nodeOTP+"\n", args...)
	if !strings.Contains(issued, enrollmentID) {
		t.Fatal("missing grant reference")
	}
	f.run(2, "", args...)
	a.counts(1, 1, 0)
	for _, name := range []string{"node.json", "token"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || info.Mode() != 0o600 {
			t.Fatal("expected new private enrollment outputs")
		}
	}
	token, err := os.ReadFile(filepath.Join(dir, "token"))
	defer clear(token)
	if err != nil || string(token) != nodeToken+"\n" {
		t.Fatal("missing one-time credential")
	}
	data, err := os.ReadFile(filepath.Join(dir, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.assertSafe(string(data))
	var got map[string]any
	want := map[string]any{
		"InstallationID": nodeInstallation, "OrganizationID": org, "TargetID": placementID, "Role": "workload",
		"TrustGeneration": float64(7), "SigningKeyID": "work-initial", "SigningPublicKey": strings.Repeat("50", 32),
		"CA": "/etc/codename/node-ca.pem", "CAFingerprint": "sha256:" + strings.Repeat("e", 64),
		"Gateway": "https://gateway.example.test:7443", "EnrollmentAddress": "https://gateway.example.test:7444",
		"DockerSocket": "/var/run/docker.sock",
	}
	if json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("generated node configuration does not match the installer schema or verified placement")
	}
}

func checkNoNodeOutputs(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"node.json", "token"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("failed issuance left partial enrollment outputs")
		}
	}
}

func TestNodeConfigRejectsPlacementBeforeMFA(t *testing.T) {
	for name, targets := range map[string]string{
		"missing":          "",
		"multiple":         nodePlacement + "," + strings.Replace(nodePlacement, placementID, returnAgent, 1),
		"foreign":          strings.Replace(nodePlacement, org, returnAgent, 1),
		"retired":          strings.Replace(nodePlacement, "Unknown", "Decommissioned", 1),
		"server-as-target": strings.Replace(nodePlacement, placementID, nodeID, 1),
		"other-server":     strings.Replace(nodePlacement, nodeID, returnAgent, 1),
	} {
		t.Run(name, func(t *testing.T) {
			a := newEnrollmentAPI(t)
			dir := configDirectory(t)
			a.nodeConfigLogin(targets, nil).run(5, "", nodeConfigArgs(t, dir)...)
			a.counts(0, 0, 0)
			checkNoNodeOutputs(t, dir)
		})
	}
}

func TestNodeConfigRejectsInvalidInputsBeforeMFA(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.login()
	dir := configDirectory(t)
	args := nodeConfigArgs(t, dir)
	seed := putFile(t, dir, "work.seed", strings.Repeat("K", 32), 0o600)
	link := filepath.Join(dir, "other.pub")
	if err := os.Symlink(seed, link); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{
		{"--roles", "builder"}, {"--trust-generation", "0"}, {"--target-kind", "Cluster"},
		{"--signing-public-key-file", seed}, {"--signing-public-key-file", link},
		{"--signing-public-key-file", putFile(t, dir, "bad.pub", strings.Repeat("P", 32), 0o666)},
		{"--gateway", "https://gateway.example.test:7443?debug=true"}, {"--node-ca-file", "relative"},
		{"--node-docker-socket", "/run/../docker.sock"}, {"--credential-ref", "session"},
		{"--node-config-file", filepath.Join(dir, "token")},
	} {
		f.run(2, "", append(args, flags...)...)
		checkNoNodeOutputs(t, dir)
	}
	config := putFile(t, dir, "node.json", "keep", 0o600)
	f.run(2, "", args...)
	if data, err := os.ReadFile(config); err != nil || string(data) != "keep" {
		t.Fatal("existing node configuration was changed")
	}
	if _, err := os.Lstat(filepath.Join(dir, "token")); !os.IsNotExist(err) {
		t.Fatal("reserved credential not removed")
	}
	a.counts(0, 0, 0)
}

func TestNodeConfigRejectsUnusableIssuance(t *testing.T) {
	for name, replacement := range map[string][2]string{
		"missing-pin":      {"caFingerprint", "otherField"},
		"insecure-origin":  {"https://", "http://"},
		"expired":          {"2033-01-01", "2001-01-01"},
		"secret-in-origin": {"gateway.example.test", nodeToken + ".example.test"},
		"invalid-pin":      {strings.Repeat("e", 64), strings.Repeat("0", 64)},
	} {
		t.Run(name, func(t *testing.T) {
			a := newEnrollmentAPI(t)
			f := a.nodeConfigLogin(nodePlacement, func(body string) string {
				return strings.Replace(body, replacement[0], replacement[1], 1)
			})
			dir := configDirectory(t)
			f.run(9, nodeOTP, nodeConfigArgs(t, dir)...)
			checkNoNodeOutputs(t, dir)
			a.counts(1, 1, 0)
		})
	}
	a := newEnrollmentAPI(t)
	a.rejectMFA = true
	dir := configDirectory(t)
	a.nodeConfigLogin(nodePlacement, nil).run(3, nodeOTP, nodeConfigArgs(t, dir)...)
	checkNoNodeOutputs(t, dir)
	a.counts(1, 0, 0)
}

func TestNodeConfigCustomDestination(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.nodeConfigLogin(nodePlacement, nil)
	dir := configDirectory(t)
	args := append(nodeConfigArgs(t, dir), "--signing-key-id", "work-next", "--node-ca-file", "/opt/node/ca.pem",
		"--node-docker-socket", "/run/user/1000/docker.sock", "--gateway", "https://operator.example.test:18443")
	f.run(0, nodeOTP, args...)
	a.counts(1, 1, 0)
	data, err := os.ReadFile(filepath.Join(dir, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.assertSafe(string(data))
	var config struct{ SigningKeyID, CA, DockerSocket, Gateway, EnrollmentAddress string }
	if json.Unmarshal(data, &config) != nil || config.SigningKeyID != "work-next" || config.CA != "/opt/node/ca.pem" ||
		config.DockerSocket != "/run/user/1000/docker.sock" || config.Gateway != "https://operator.example.test:18443" ||
		config.EnrollmentAddress != "https://gateway.example.test:7444" {
		t.Fatal("custom workload settings changed the registration origin or were omitted")
	}
}

func TestNodeConfigRefusesCursorLoopBeforeMFA(t *testing.T) {
	var attempts atomic.Int32
	f := fleetLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) > 2 || r.Method != http.MethodGet || r.URL.Path != nodePath+"/targets" {
			t.Error("unexpected operation before resolving target pages")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"items":[],"nextPageToken":"repeat"}`)
	})
	dir := configDirectory(t)
	f.run(9, "", nodeConfigArgs(t, dir)...)
	checkNoNodeOutputs(t, dir)
}

func TestNodeConfigKeepsConnectorGrantSeparate(t *testing.T) {
	f := fleetLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != nodePath+"/tokens" || r.Header.Get("Codename-Step-Up") != issueProof {
			t.Error("a connector grant must not look up a Docker target")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		checkFleetRequest(t, r, `{"kind":"enrollment","targetRef":{"kind":"Cluster","uid":"`+nodeID+`"},"roles":["cluster-connector"],"ttlSeconds":600}`)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":%q,"metadata":{"uid":%q,"kind":"enrollment","expiresAt":"2033-01-01T00:00:00Z"}}`, nodeToken, enrollmentID)
	})
	dir := configDirectory(t)
	proof := putFile(t, dir, "proof", issueProof+"\n", 0o600)
	token := filepath.Join(dir, "token")
	f.run(0, "", "token", "create", "--org-id", org, "--kind", "enrollment",
		"--target-kind", "Cluster", "--target-id", nodeID, "--roles", "cluster-connector",
		"--ttl", "10m", "--credential-file", token, "--step-up-file", proof)
	value, err := os.ReadFile(token)
	defer clear(value)
	if err != nil || string(value) != nodeToken+"\n" {
		t.Fatal("connector grant missing")
	}
	if _, err := os.Lstat(filepath.Join(dir, "node.json")); !os.IsNotExist(err) {
		t.Fatal("connector grant wrote a workload configuration")
	}
}

func TestNodeConfigEdgeEnrollment(t *testing.T) {
	a := newEnrollmentAPI(t)
	a.grantRole = "edge"
	f := a.nodeConfigLogin(nodePlacement, nil)
	dir := configDirectory(t)
	args := append(nodeConfigArgs(t, dir),
		"--roles", "edge", "--edge-directory", "/var/lib/codename-routes",
		"--edge-acme-resolver", "public", "--edge-api", "127.0.0.1:8081",
		"--edge-peer", "10.8.0.23:35000-35999", "--edge-peer", "[fd00::12]:4400",
		"--edge-reserved-host", "management.example.test")
	f.run(0, nodeOTP+"\n", args...)
	a.counts(1, 1, 0)
	data, err := os.ReadFile(filepath.Join(dir, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.assertSafe(string(data))
	var got struct {
		TargetID, Role string
		Edge           struct {
			Directory, Listener, TraefikAPI, EntryPoint, ACMEResolver string
			ReservedHosts                                             []string
			PeerRanges                                                []struct {
				Address     string
				First, Last int
			}
		}
	}
	if json.Unmarshal(data, &got) != nil || got.Role != "edge" || got.TargetID != placementID ||
		strings.Contains(string(data), "DockerSocket") || strings.Contains(string(data), "WorkloadLogBytes") {
		t.Fatal("unexpected edge installation identity or unrelated runtime settings")
	}
	edge := got.Edge
	if edge.Directory != "/var/lib/codename-routes" || edge.Listener != "127.0.0.1:443" || edge.TraefikAPI != "127.0.0.1:8081" ||
		edge.EntryPoint != "websecure" || edge.ACMEResolver != "public" || !reflect.DeepEqual(edge.ReservedHosts, []string{"management.example.test"}) ||
		len(edge.PeerRanges) != 2 || edge.PeerRanges[0].Address != "10.8.0.23" || edge.PeerRanges[0].First != 35000 || edge.PeerRanges[0].Last != 35999 ||
		edge.PeerRanges[1].Address != "fd00::12" || edge.PeerRanges[1].First != 4400 || edge.PeerRanges[1].Last != 4400 {
		t.Fatal("edge listener, resolver or granted target range changed")
	}
}

func TestNodeConfigRejectsRoleMixingAndInvalidPeersBeforeMFA(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.login()
	dir := configDirectory(t)
	base := nodeConfigArgs(t, dir)
	edge := append(nodeConfigArgs(t, dir), "--roles", "edge", "--edge-directory", "/var/lib/routes", "--edge-acme-resolver", "le", "--edge-peer", "10.8.0.12:23000-23100")
	for _, opts := range [][]string{{"--roles", "edge"}, {"--edge-listener", "127.0.0.1:80"}, {"--roles", "workload,edge"}, {"--node-log-bytes", "65535"}, {"--node-log-bytes", "67108865"}} {
		f.run(2, "", append(base, opts...)...)
	}
	for _, opts := range [][]string{
		{"--node-log-bytes", "-1"}, {"--node-docker-socket", "/run/docker.sock"}, {"--edge-api", "0.0.0.0:8080"},
		{"--edge-listener", "127.0.0.1:8080"}, {"--edge-listener", "[::1]:0"}, {"--edge-directory", "routes"},
		{"--edge-peer", "10.8.0.12:120-10"}, {"--edge-peer", "127.0.0.1:9090"}, {"--edge-peer", "10.8.0.12:0"},
		{"--edge-peer", "example.test:80"}, {"--edge-peer", "10.8.0.12:200-65536"}, {"--edge-entry-point", "traefik"},
		{"--edge-reserved-host", "not allowed"}, {"--edge-acme-resolver", "bad\nvalue"},
	} {
		f.run(2, "", append(edge, opts...)...)
	}
	checkNoNodeOutputs(t, dir)
	a.counts(0, 0, 0)
}

func TestOversizedRoutingConfigStopsBeforeTokenIssuance(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.login()
	dir := configDirectory(t)
	args := append(nodeConfigArgs(t, dir), "--roles", "edge", "--edge-directory", "/var/lib/routes",
		"--edge-acme-resolver", "le", "--edge-peer", "10.8.0.12:23000-23100")
	var hosts []string
	for i := range 3000 {
		hosts = append(hosts, fmt.Sprintf("reserved-%04d.example.test", i))
	}
	f.run(2, "", append(args, "--edge-reserved-host", strings.Join(hosts, ","))...)
	a.counts(0, 0, 0)
	checkNoNodeOutputs(t, dir)
}

func TestNodeConfigLogSettings(t *testing.T) {
	for _, n := range []int{-1, 65536, 67108864} {
		a := newEnrollmentAPI(t)
		f := a.nodeConfigLogin(nodePlacement, nil)
		dir := configDirectory(t)
		args := append(nodeConfigArgs(t, dir), "--node-log-bytes", fmt.Sprint(n))
		f.run(0, nodeOTP+"\n", args...)
		data, err := os.ReadFile(filepath.Join(dir, "node.json"))
		var cfg struct{ WorkloadLogBytes int }
		if err != nil || json.Unmarshal(data, &cfg) != nil || cfg.WorkloadLogBytes != n {
			t.Fatal("workload log setting did not survive node config generation")
		}
	}
}

func TestNodeConfigPinsWorkloadRelay(t *testing.T) {
	const image = "docker.io/library/busybox@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec"
	a := newEnrollmentAPI(t)
	f := a.nodeConfigLogin(nodePlacement, nil)
	dir := configDirectory(t)
	args := nodeConfigArgs(t, dir)
	valid := append(args, "--uplink-address", "10.23.1.9", "--uplink-peer", "10.23.1.10", "--uplink-image", image)
	for _, flags := range [][]string{
		{"--uplink-peer", "10.23.1.10"}, {"--uplink-peer", "8.8.8.8"}, {"--uplink-address", "[::1]"},
		{"--uplink-address", "127.0.0.1"}, {"--uplink-image", "registry.example.test/relay:latest"},
		{"--roles", "edge"}, {"--uplink-image", "invalid"},
	} {
		f.run(2, "", append(valid, flags...)...)
		checkNoNodeOutputs(t, dir)
	}
	f.run(2, "", append(nodeConfigArgs(t, dir), "--uplink-address", "10.23.1.9")...)
	a.counts(0, 0, 0)
	f.run(0, nodeOTP+"\n", valid...)
	a.counts(1, 1, 0)
	data, err := os.ReadFile(filepath.Join(dir, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.assertSafe(string(data))
	var out struct {
		DockerUplink struct {
			Address, Image string
			Peers          []string
		}
	}
	if json.Unmarshal(data, &out) != nil || out.DockerUplink.Address != "10.23.1.9" ||
		!reflect.DeepEqual(out.DockerUplink.Peers, []string{"10.23.1.10"}) || out.DockerUplink.Image != image {
		t.Fatal("approved workload uplink configuration was not preserved")
	}
}
