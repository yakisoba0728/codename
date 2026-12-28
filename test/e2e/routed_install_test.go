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
	layout, digest := s.deployImageVariant(t, "baseline")
	image := routedCLIImage{tag: "baseline", layout: layout, digest: digest}
	r, edge := s.installRoutedCLI(t, image)
	scope := r.declareRoutedCLI(t, image, "/cli-ready")
	op := r.deployRoutedCLI(t, scope, digest)
	route := r.checkRouteGeneration(t, op.Metadata.Uid)
	backends, err := edge.servingBackends(t.Context(), route)
	require(t, err)
	if len(backends) != 1 {
		t.Fatal("expected the installed node to be the only routed backend")
	}
	s.nodeBackend(t, r.node, backends)
	workload := r.servingWorkload(t, r.node, digest)
	variant, instance, status, err := edge.request(t.Context())
	require(t, err)
	if status != http.StatusOK || variant != "baseline" || instance == "" || instance != workload.Instance {
		t.Fatal("HTTPS did not reach the installed workload revision")
	}
	r.checkRoutedReadiness(t, edge, op.Metadata.Uid)
	assertRoleCanaries(t, s)
	t.Log("Signed route completion and HTTPS 200 matched the deployed Docker instance")
}

type routedCLIImage struct {
	tag, layout, digest string
}

func (r *deployTenant) imageRef(image routedCLIImage) string {
	return strings.TrimPrefix(r.stack.registryOrigin(), "https://") + "/" + r.repository + ":" + image.tag
}

func (s *fullStack) installRoutedCLI(t *testing.T, first routedCLIImage, others ...routedCLIImage) (*deployTenant, *roleEdge) {
	t.Helper()
	r := &deployTenant{stack: s, repository: "e2e/cli-routed"}
	s.applyRoutedCLI(t, nil, "registry", "set", "--name", "images", "--image", r.imageRef(first))
	r.publishCLIImages(t, append([]routedCLIImage{first}, others...))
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
	return r, edge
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

func (r *deployTenant) publishCLIImages(t *testing.T, images []routedCLIImage) {
	t.Helper()
	generation := r.cliRegistry(t)
	key := filepath.Join(t.TempDir(), "ci.pem")
	var created struct{ Created bool }
	r.stack.reviewCLI([]string{"artifact", "keygen", "--ci-key-file", key}, "", &created)
	if !created.Created {
		t.Fatal("missing CI key result")
	}
	for i, image := range images {
		r.publishCLIImage(t, image, generation, key, i == 0)
	}
	require(t, os.Remove(key))
}

func (r *deployTenant) publishCLIImage(t *testing.T, image routedCLIImage, generation server.Generation, key string, register bool) {
	t.Helper()
	s := r.stack
	dir := t.TempDir()
	annotation, trust := filepath.Join(dir, "approval.json"), filepath.Join(dir, "trust.json")
	var signed struct{ Subject, ArtifactType string }
	s.reviewCLI([]string{"artifact", "sign", "--org", s.org, "--registry-id", r.registry.String(), "--registry-generation", strconv.FormatInt(generation, 10),
		"--image", r.imageRef(image), "--digest", image.digest, "--platform", "linux/" + runtime.GOARCH, "--ci-key-file", key,
		"--annotation-file", annotation, "--trust-file", trust}, "", &signed)
	host := strings.TrimPrefix(s.registryOrigin(), "https://")
	if signed.Subject != host+"/"+r.repository+"@"+image.digest || signed.ArtifactType != approvalType {
		t.Fatal("approval does not name the fixture image")
	}
	if register {
		data, err := os.ReadFile(trust)
		require(t, err)
		var keys []deployRegistryTrust
		require(t, json.Unmarshal(data, &keys))
		if len(keys) != 1 || keys[0].Registry != r.registry || keys[0].Organization.String() != s.org || int64(keys[0].Generation) != generation {
			t.Fatal("incorrect CI trust binding")
		}
		s.configureDeployIntake(t, keys)
		r.owner = caller{"owner", s.owner.session, s.api}
	}
	data, err := os.ReadFile(annotation)
	require(t, err)
	var annotations map[string]map[string]string
	require(t, json.Unmarshal(data, &annotations))
	proof := annotations["$manifest"][approvalAnnotation]
	if proof == "" {
		t.Fatal("missing OCI manifest annotation")
	}
	s.publish(image.layout, publishJob{Registry: host, Repository: r.repository, Tag: image.tag, Image: image.digest, Approval: proof}, nil)
}

func (r *deployTenant) declareRoutedCLI(t *testing.T, image routedCLIImage, path string) []string {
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
	s.applyRoutedCLI(t, scope, "app", "create", "hello", "--image", r.imageRef(image), "--group-name", "primary", "--port", "8080", "--health-path", path)
	r.application = s.namedUID(t, r.environment+"/applications", "hello").String()
	r.seedApprovedRoute(t)
	return scope
}

func (r *deployTenant) deployRoutedCLI(t *testing.T, scope []string, digest string) server.Operation {
	t.Helper()
	s := r.stack
	s.applyRoutedCLI(t, scope, "artifact", "submit", "hello", "--registry-name", "images", "--digest", digest)
	t.Log("CLI artifact submission passed")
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
