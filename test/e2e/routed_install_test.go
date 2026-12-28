//go:build linux && deploy && integration

package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

// TestRoutedNodeCLI exercises both shipped installers. The isolated stack
// preapproves the lab hostname and supplies a lab CA, as in TestE2E05.
// Neither agent gets a hand-written session or a runtime registration.
func TestRoutedNodeCLI(t *testing.T) {
	s := startStackProfile(t, "standard", prepareRoleEdge)
	r := &deployTenant{stack: s, repository: "e2e/cli-routed"}
	imageName := strings.TrimPrefix(s.registryOrigin(), "https://") + "/" + r.repository + ":baseline"
	s.applyRoutedCLI(t, nil, "registry", "set", "--name", "images", "--image", imageName)
	digest := r.publishCLIImage(t, imageName)
	t.Log("CLI registry, CI signing and external approval publication passed")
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
	op := r.deployRoutedCLI(t, imageName, digest)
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
	r.checkRoutedReadiness(t, edge, op.Metadata.Uid)
	assertRoleCanaries(t, s)
	t.Log("Signed route completion and HTTPS 200 matched the deployed Docker instance")
}

func (r *deployTenant) checkRoutedReadiness(t *testing.T, edge *roleEdge, op server.UID) {
	t.Helper()
	completed := func(action string) *agentwire.WorkInput {
		t.Helper()
		var raw []byte
		require(t, r.stack.admin.QueryRow(t.Context(), `SELECT i.canonical_input FROM codename.step_signing_intents i
JOIN codename.signed_envelopes e USING (org_id,operation_id,step_no,sequence_no)
JOIN codename.work_receipts w USING (org_id,operation_id,step_no,sequence_no)
WHERE i.org_id=$1 AND i.operation_id=$2 AND i.authorized_action=$3
 AND w.phase='Completed' AND coalesce(w.result_code,'')=''`, r.stack.org, op.String(), action).Scan(&raw))
		msg, err := agentwire.DecodeEnvelopeInput(raw)
		require(t, err)
		return msg
	}
	probe := completed("EnsureRevision").GetEnsureRevision().GetSettings().GetReadiness()
	if probe.GetHttpPath() != "/cli-ready" || probe.GetPort() != 8080 || probe.GetTimeoutSeconds() != 3 || probe.GetIntervalSeconds() != 10 {
		t.Fatal("workload receipt does not cover the declared readiness")
	}
	backends := completed("ApplyRoute").GetApplyRoute().GetBackends()
	if len(backends) != 1 || backends[0].GetHealth().GetPath() != "/cli-ready" || backends[0].GetHealth().GetHttpSuccessMax() != 399 {
		t.Fatal("edge receipt does not cover the selected workload's readiness")
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+edge.public+"/cli-checks", nil)
	require(t, err)
	req.Host = roleRouteHost
	response, err := edge.client.Do(req)
	require(t, err)
	defer func() { _ = response.Body.Close() }()
	count, err := strconv.Atoi(response.Header.Get("X-Codename-Fixture-Checks"))
	require(t, err)
	if response.StatusCode != http.StatusNoContent || count < 2 {
		t.Fatal("distinct workload and edge readiness requests did not reach the container")
	}
	t.Logf("Signed workload and edge readiness verified, %d requests reached the dedicated readiness path", count)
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

func (r *deployTenant) cliRegistry(t *testing.T) server.Generation {
	t.Helper()
	s := r.stack
	var page server.ListRegistry200JSONResponse
	s.reviewCLI([]string{"registry", "list", "--org", s.org}, "", &page)
	if len(page.Items) != 1 || page.Items[0].Name != "images" || page.Items[0].Generation == nil {
		t.Fatal("registry list did not expose the new registry generation")
	}
	r.registry = work.ID(page.Items[0].Uid)
	var reg server.RegistrySummary
	s.reviewCLI([]string{"registry", "show", "--org", s.org, "--registry-id", r.registry.String()}, "", &reg)
	if reg.Uid != page.Items[0].Uid || reg.Generation == nil || *reg.Generation != *page.Items[0].Generation ||
		*reg.Generation < 1 || reg.Origin != s.registryOrigin() || reg.Repository != r.repository {
		t.Fatal("registry details disagree with the selected image or generation")
	}
	return *reg.Generation
}

func (r *deployTenant) publishCLIImage(t *testing.T, imageName string) string {
	t.Helper()
	s := r.stack
	generation := r.cliRegistry(t)
	layout, digest := s.deployImageVariant(t, "baseline")
	dir := t.TempDir()
	key := filepath.Join(dir, "ci.pem")
	annotation, trust := filepath.Join(dir, "approval.json"), filepath.Join(dir, "trust.json")
	var created struct{ Created bool }
	s.reviewCLI([]string{"artifact", "keygen", "--ci-key-file", key}, "", &created)
	if !created.Created {
		t.Fatal("missing CI key result")
	}
	var signed struct{ Subject, ArtifactType string }
	s.reviewCLI([]string{"artifact", "sign", "--org", s.org, "--registry-id", r.registry.String(), "--registry-generation", strconv.FormatInt(generation, 10),
		"--image", imageName, "--digest", digest, "--platform", "linux/" + runtime.GOARCH, "--ci-key-file", key,
		"--annotation-file", annotation, "--trust-file", trust}, "", &signed)
	require(t, os.Remove(key))
	host := strings.TrimPrefix(s.registryOrigin(), "https://")
	if signed.Subject != host+"/"+r.repository+"@"+digest || signed.ArtifactType != approvalType {
		t.Fatal("approval does not name the fixture image")
	}
	data, err := os.ReadFile(trust)
	require(t, err)
	var keys []deployRegistryTrust
	require(t, json.Unmarshal(data, &keys))
	if len(keys) != 1 || keys[0].Registry != r.registry || keys[0].Organization.String() != s.org || int64(keys[0].Generation) != generation {
		t.Fatal("incorrect CI trust binding")
	}
	s.configureDeployIntake(t, keys)
	r.owner = caller{"owner", s.owner.session, s.api}
	data, err = os.ReadFile(annotation)
	require(t, err)
	var annotations map[string]map[string]string
	require(t, json.Unmarshal(data, &annotations))
	proof := annotations["$manifest"][approvalAnnotation]
	if proof == "" {
		t.Fatal("missing OCI manifest annotation")
	}
	s.publish(layout, publishJob{Registry: host, Repository: r.repository, Tag: "baseline", Image: digest, Approval: proof}, nil)
	return digest
}

func (r *deployTenant) deployRoutedCLI(t *testing.T, imageName, digest string) server.Operation {
	t.Helper()
	s := r.stack
	s.applyRoutedCLI(t, nil, "project", "create", "--name", "storefront")
	project := s.namedUID(t, r.orgPath()+"/projects", "storefront").String()
	projectPath := r.orgPath() + "/projects/" + project
	scope := []string{"--project", project}
	s.applyRoutedCLI(t, scope, "env", "create", "--name", "staging")
	env := s.namedUID(t, projectPath+"/environments", "staging").String()
	r.environment = projectPath + "/environments/" + env
	scope = append(scope, "--environment", env)
	s.applyRoutedCLI(t, scope, "placement-group", "apply", "--name", "primary", "--server-name", "cli-workload", "--edge-server-name", "cli-edge")
	r.group = s.namedUID(t, r.orgPath()+"/placement-groups", "primary").String()
	s.applyRoutedCLI(t, scope, "app", "create", "hello", "--image", imageName, "--group-name", "primary", "--port", "8080", "--health-path", "/cli-ready")
	r.application = s.namedUID(t, r.environment+"/applications", "hello").String()
	r.seedApprovedRoute(t)
	s.applyRoutedCLI(t, scope, "artifact", "submit", "hello", "--registry-name", "images", "--digest", digest)
	t.Log("CLI project, environment, placement names, application and artifact submission passed")
	return s.applyRoutedCLI(t, scope, "app", "deploy", "hello", "--registry-name", "images", "--digest", digest)
}

func (s *fullStack) applyRoutedCLI(t *testing.T, scope []string, args ...string) server.Operation {
	t.Helper()
	t.Logf("Reviewing CLI %s %s", args[0], args[1])
	var plan server.ChangePlan
	s.reviewCLI(append(append(args, "--org", s.org, "--dry-run"), scope...), "", &plan)
	if plan.Status == nil || plan.Status.Phase != "Ready" || plan.Metadata.Org == nil || plan.Metadata.Org.String() != s.org ||
		len(plan.Status.RequiredApprovals) != 0 || plan.Status.Digest == "" {
		t.Fatalf("%s %s did not yield a ready organization plan", args[0], args[1])
	}
	apply := []string{"plan", "apply", plan.Metadata.Uid.String(), "--org", s.org, "--plan-digest", plan.Status.Digest, "--non-interactive", "--no-wait", "--yes"}
	var otp string
	if slices.ContainsFunc(plan.Status.Conditions, func(c server.Condition) bool { return c.Type == "ApplyStepUpRequired" && c.Status == "True" }) {
		apply = append(apply, "--totp-stdin")
		otp = s.owner.totp.code(t) + "\n"
	}
	var op server.Operation
	s.reviewCLI(append(apply, scope...), otp, &op)
	return s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
}
