//go:build linux && deploy && integration

package e2e

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
)

// TestRoutedNodeCLI exercises both shipped installers. The isolated stack
// preapproves the lab hostname and supplies a lab CA, as in TestE2E05.
// Neither agent gets a hand-written session or a runtime registration.
func TestRoutedNodeCLI(t *testing.T) {
	s := startStackProfile(t, "standard", prepareRoleEdge)
	r := prepareDeployTenant(t, s, "e2e/cli-routed")
	key := newRoleDeploy(t, s, r)
	daemon := s.daemons()[0]
	r.connectRegistry(t, daemon)
	address, source := s.nodeRouteNetwork(t, daemon)
	image := roleProbeImage(t)
	require(t, daemon.LoadPinnedImage(t.Context(), image))
	edge, root, caPath := s.startRoleTraefik(t)
	edge.node = s.addCLIServer(t, "cli-edge", "--roles", "edge")
	edgeConfig := edge.node.issueTokenCLI(t, "--roles", "edge", "--edge-directory", root,
		"--edge-listener", edge.public, "--edge-api", edge.management,
		"--edge-acme-resolver", roleACMEResolver, "--edge-peer", address.String()+":32768-65535")
	edge.node.enrollConfigured(t, edgeConfig, "SSL_CERT_FILE="+caPath)
	t.Log("CLI edge registration, approval, installed session and checkpoint passed")

	n := s.addCLIServer(t, "cli-workload", "--roles", "workload", "--private-address", address.String())
	n.daemon = daemon
	socket, _ := n.workloadConfig(t)["dockerSocket"].(string)
	workloadConfig := n.issueTokenCLI(t, "--node-docker-socket", socket, "--uplink-address", address.String(),
		"--uplink-peer", source.String(), "--uplink-image", image)
	n.enrollConfigured(t, workloadConfig)
	t.Log("CLI workload registration and installed Docker uplink passed")
	r.node = n
	r.declareRoutedApp(t, edge.node.server, n.server.String())
	digest := r.installRoleImage(t, "baseline", key)
	op := r.releaseImage(t, digest)
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
	route := r.checkRouteGeneration(t, op.Metadata.Uid)
	backends, err := edge.servingBackends(t.Context(), route)
	require(t, err)
	if len(backends) != 1 {
		t.Fatal("expected the installed node to be the only routed backend")
	}
	s.nodeBackend(t, n, backends)
	workload := r.servingWorkload(t, n, digest)
	variant, instance, status, err := edge.request(t.Context())
	require(t, err)
	if status != http.StatusOK || variant != "baseline" || instance == "" || instance != workload.Instance {
		t.Fatal("HTTPS did not reach the installed workload revision")
	}
	assertRoleCanaries(t, s)
	t.Log("Signed route completion and HTTPS 200 matched the deployed Docker instance")
}

func (n *stackNode) enrollConfigured(t *testing.T, config string, env ...string) {
	t.Helper()
	process := n.nodeCommand(t, config, false, append(bytes.Clone(n.token), '\n'))
	process.waitFor(t, "is waiting for approval")
	n.approveCLI(t, n.agent, "sha256:"+process.fingerprint(t).String(), "")
	if process.exit(t) != 0 {
		t.Fatal("approved enrollment did not finish")
	}
	n.expectNodePhase(t, "enrolled")
	n.startInstalled(t, env...)
	n.waitFirstCheckpoint(t)
}
