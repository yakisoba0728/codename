package bootstrap

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/workcodec"
)

func edgeInstallFixture(t *testing.T) (*installFixture, map[string]any) {
	t.Helper()
	f := newInstallFixture(t)
	f.authority.role, f.authority.phase = agentwire.EdgeRole, "issued"
	delete(f.spec, "DockerSocket")
	f.spec["Role"] = "edge"
	edge := map[string]any{
		"directory": t.TempDir(), "listener": "127.0.0.1:443", "traefikApi": "127.0.0.1:8080",
		"entryPoint": "websecure", "acmeResolver": "public", "reservedHosts": []string{"manage.example.test"},
		"peerRanges": []map[string]any{{"address": "10.23.0.14", "first": 30000, "last": 30100}},
	}
	f.spec["Edge"] = edge
	return f, edge
}

func TestNodeInstallEdgeBindsEnrollmentAndRestarts(t *testing.T) {
	f, edge := edgeInstallFixture(t)
	gateway, hellos := f.gateway()
	f.spec["Gateway"] = gateway
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "local status prepared")
	if dir, err := os.Stat(filepath.Join(edge["directory"].(string), "dynamic")); err != nil || !dir.IsDir() || f.served() != 0 {
		t.Fatal("edge prepare did not initialize the route store locally")
	}
	f.expect(f.args(), f.token(), 0, "local status enrolled")
	f.env()
	if os.Getenv(sessionConfigEnv) != "" || os.Getenv(edgeSessionConfigEnv) != "" {
		t.Fatal("edge used competing session settings")
	}
	first := f.connect(hellos, 1)
	if len(first.Roles) != 1 || first.Roles[0] != workcodec.EdgeRole || first.TargetKind != workcodec.ServerTarget ||
		first.TargetId != enrollTarget || first.AgentId != enrollRequest || first.JournalInstance == "" {
		t.Fatal("edge started with the wrong enrolled identity or role")
	}
	f.assertRerun()
	f.env()
	again := f.connect(hellos, 1)
	if first.JournalInstance != again.JournalInstance || first.AgentId != again.AgentId || again.EnrollmentGeneration != 1 ||
		!bytes.Equal(first.JournalDigest, again.JournalDigest) || bytes.Equal(first.ClientNonce, again.ClientNonce) {
		t.Fatal("recreated edge environment lost its journal, identity or fresh session")
	}
}

func TestNodeInstallEdgeValidatesBeforeEnrollment(t *testing.T) {
	f, edge := edgeInstallFixture(t)
	for _, field := range []string{"WorkloadLogBytes", "DockerSocket", "Kubernetes"} {
		f.spec[field] = map[string]any{"WorkloadLogBytes": 65536, "DockerSocket": "/run/docker.sock", "Kubernetes": map[string]any{"routing": true}}[field]
		f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
		delete(f.spec, field)
	}
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"directory", f.dir}, {"directory", filepath.Join(f.dir, "routes")}, {"directory", filepath.Dir(f.dir)},
		{"listener", "0.0.0.0:443"}, {"traefikApi", "10.1.1.1:8080"}, {"acmeResolver", ""}, {"entryPoint", "traefik"},
		{"peerRanges", []string{}}, {"peerRanges", []map[string]any{{"address": "127.0.0.1", "first": 1, "last": 1}}},
		{"reservedHosts", []string{"not a hostname"}}, {"directory", "/var/lib/can't-quote"},
	} {
		old := edge[tc.key]
		edge[tc.key] = tc.value
		f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
		edge[tc.key] = old
	}
	alias := f.path("route-link")
	if err := os.Symlink(edge["directory"].(string), alias); err != nil {
		t.Fatal(err)
	}
	edge["directory"] = alias
	f.expect(f.args(), f.token(), 2, errNodeRoutes.Error())
	if f.served() != 0 || exists(filepath.Join(f.dir, "install.json")) {
		t.Fatal("invalid edge settings pinned a configuration or consumed the enrollment token")
	}
}

func TestNodeInstallPreservesApprovedUplink(t *testing.T) {
	const image = "docker.io/library/busybox@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec"
	f := newInstallFixture(t)
	f.authority.phase = "issued"
	uplink := map[string]any{"address": "10.23.1.9", "peers": []string{"10.23.1.10"}, "image": "busybox:latest"}
	f.spec["DockerUplink"] = uplink
	f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
	if f.served() != 0 || exists(filepath.Join(f.dir, "install.json")) {
		t.Fatal("invalid relay image consumed the grant")
	}
	uplink["image"] = image
	f.expect(f.args(), f.token(), 0, "local status enrolled")
	f.env()
	var reg runtimeRegistration
	if json.Unmarshal([]byte(os.Getenv(runtimeConfigEnv)), &reg, json.RejectUnknownMembers(true)) != nil ||
		reg.DockerUplink == nil || reg.DockerUplink.Address.String() != "10.23.1.9" ||
		len(reg.DockerUplink.Peers) != 1 || reg.DockerUplink.Peers[0].String() != "10.23.1.10" || reg.DockerUplink.Image != image {
		t.Fatal("installed workload did not retain the reviewed relay settings")
	}
	f.assertRerun()
	uplink["peers"] = []string{"10.23.1.11"}
	f.expect(f.args(), nil, 2, errNodeState.Error())
}
