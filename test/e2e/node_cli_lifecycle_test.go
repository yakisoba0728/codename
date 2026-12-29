//go:build linux && deploy && integration

package e2e

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	clientbootstrap "github.com/codename-dev/codename/internal/client/bootstrap"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/work"
)

// TestNodeCLILifecycle follows the operator guide. The second server is created,
// reviewed and approved by the CLI; its identity comes from the shipped installer.
func TestNodeCLILifecycle(t *testing.T) {
	var issuer ed25519.PrivateKey
	s := startFullStack(t, func(s *fullStack) {
		// Simulate only the validity window of a certificate in this temporary
		// installation. The shipped signer runs the return challenge and issuance.
		seed, err := os.ReadFile(filepath.Join(s.dir, "signer/node-ca.seed"))
		require(t, err)
		defer clear(seed)
		issuer = ed25519.NewKeyFromSeed(seed)
		t.Cleanup(func() { clear(issuer) })
	})
	first := s.enrollNode(t, "node-1", s.daemons()[0])
	n := s.addCLINode(t, "node-2")
	n.installCLI(t)
	n.startInstalled(t)
	n.waitFirstCheckpoint(t)
	n.checkResourcesCLI(t)
	t.Log("두 번째 노드 설치 재개, 토큰 재사용 거부, 지문 승인과 mTLS 연결 후 CPU·메모리·디스크 조회 확인")
	n.returnCLI(t, issuer)
	n.retireCLI(t)
	if !first.session.running() || first.server == n.server || first.target == n.target {
		t.Fatal("the second installation did not keep a distinct live first node")
	}
	assertRoleCanaries(t, s)
}

func (s *fullStack) nodePlanCLI(t *testing.T, args ...string) server.ChangePlan {
	t.Helper()
	var plan server.ChangePlan
	s.reviewCLI(append(args, "--org-id", s.org, "--dry-run"), "", &plan)
	if plan.Status == nil || plan.Metadata.Org == nil || plan.Metadata.Org.String() != s.org {
		t.Fatal("missing scoped node plan")
	}
	return plan
}

func (s *fullStack) applyNodeCLI(t *testing.T, plan server.ChangePlan, confirm string, stepUp bool) {
	t.Helper()
	if plan.Status.Phase != "Ready" || len(plan.Status.RequiredApprovals) != 0 {
		t.Fatal("the reviewed node plan is not ready")
	}
	args := []string{"plan", "apply", plan.Metadata.Uid.String(), "--org", s.org,
		"--plan-digest", plan.Status.Digest, "--non-interactive", "--no-wait"}
	if confirm == "" {
		args = append(args, "--yes")
	} else {
		if plan.Status.SubjectName == nil || *plan.Status.SubjectName != confirm {
			t.Fatal("the reviewed plan did not name the intended subject")
		}
		args = append(args, "--confirm", confirm)
	}
	var otp string
	if stepUp {
		args = append(args, "--totp-stdin")
		otp = s.owner.totp.code(t) + "\n"
	}
	var result server.Operation
	s.reviewCLI(args, otp, &result)
	if result.Status == nil || result.Status.Phase != server.OperationPhaseSucceeded {
		t.Fatal("the node plan did not finish in its apply transaction")
	}
}

func (s *fullStack) addCLINode(t *testing.T, name string) *stackNode {
	t.Helper()
	n := s.addCLIServer(t, name)
	n.daemon = s.daemons()[1]
	return n
}

func (s *fullStack) addCLIServer(t *testing.T, name string, flags ...string) *stackNode {
	t.Helper()
	args := append([]string{"server", "add", "--name", name}, flags...)
	s.applyNodeCLI(t, s.nodePlanCLI(t, args...), "", false)
	var hosts server.ServerPage
	s.reviewCLI([]string{"server", "list", "--org-id", s.org}, "", &hosts)
	n := &stackNode{s: s, name: name, org: s.org, dir: filepath.Join(s.dir, name)}
	for _, host := range hosts.Items {
		if host.Metadata.Name == name {
			n.server = work.ID(host.Metadata.Uid)
		}
	}
	var targets server.TargetPage
	s.reviewCLI([]string{"target", "list", "--org-id", s.org}, "", &targets)
	for _, target := range targets.Items {
		if target.Spec.ServerRef != nil && work.ID(*target.Spec.ServerRef) == n.server {
			if n.target != (work.ID{}) || target.Spec.Runtime != "docker" {
				t.Fatal("ambiguous Docker target")
			}
			n.target = work.ID(target.Metadata.Uid)
		}
	}
	if n.server == (work.ID{}) || n.target == (work.ID{}) || n.target == n.server {
		t.Fatal("server list and target list did not expose distinct bound IDs")
	}
	return n
}

func (n *stackNode) issueTokenCLI(t *testing.T, options ...string) string {
	t.Helper()
	source := t.TempDir()
	path, config := filepath.Join(source, "token"), filepath.Join(source, "node.json")
	ca, key := filepath.Join(source, "node-ca.pem"), filepath.Join(source, "work.pub")
	require(t, os.WriteFile(ca, pemBlock("CERTIFICATE", n.s.nodeCA), 0o600))
	require(t, os.WriteFile(key, n.s.workKey, 0o600))
	var issued server.TokenIssued
	args := []string{"token", "create", "--org-id", n.org, "--kind", "enrollment",
		"--target-id", n.server.String(), "--ttl", "10m", "--credential-file", path, "--node-config-file", config,
		"--installation-id", n.s.installation.String(), "--trust-generation", "1", "--node-ca-file", ca,
		"--signing-key-id", stackSigningKey, "--signing-public-key-file", key,
		"--gateway", "https://" + n.s.gateway(), "--non-interactive", "--totp-stdin"}
	n.s.reviewCLI(append(args, options...), n.s.owner.totp.code(t)+"\n", &issued)
	if issued.Token != "" || issued.Metadata.Kind != "enrollment" || !issued.Metadata.ExpiresAt.After(time.Now()) ||
		issued.CaFingerprint == nil || *issued.CaFingerprint != "sha256:"+n.s.nodeCAFingerprint().String() || issued.EnrollmentURL == nil {
		t.Fatal("the CLI did not return safe, usable enrollment metadata")
	}
	info, err := os.Lstat(path)
	require(t, err)
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatal("the enrollment credential file is not private")
	}
	data, err := os.ReadFile(path)
	require(t, err)
	require(t, os.Remove(path))
	if len(data) < 2 || data[len(data)-1] != '\n' || bytes.Count(data, []byte{'\n'}) != 1 {
		t.Fatal("expected one enrollment credential")
	}
	n.agent, n.token = work.ID(issued.Metadata.Uid), data[:len(data)-1]
	n.s.canary("enrollment token", n.token)
	t.Cleanup(func() { clear(data) })
	return config
}

func (n *stackNode) nodeCommand(t *testing.T, config string, status bool, input []byte) *agentProcess {
	t.Helper()
	return n.s.startAgent(t, n.name+" installer", func(output io.Writer) (*os.Process, func() error, error) {
		return execargv.StartProductFixtureNode(n.s.ctx, n.s.binary("codename-agent"), n.dir, config, status,
			bytes.NewReader(input), output)
	})
}

func (n *stackNode) expectNodePhase(t *testing.T, phase string) {
	t.Helper()
	probe := n.nodeCommand(t, "", true, nil)
	if probe.exit(t) != 0 || !bytes.Contains(probe.text(), []byte("local status "+phase+" ")) {
		t.Fatalf("expected %s to be %s", n.name, phase)
	}
}

func (n *stackNode) installCLI(t *testing.T) {
	t.Helper()
	socket, _ := n.workloadConfig(t)["dockerSocket"].(string)
	if socket == "" {
		t.Fatal("missing workload socket")
	}
	config := n.issueTokenCLI(t, "--node-docker-socket", socket)
	first := n.nodeCommand(t, config, false, append(bytes.Clone(n.token), '\n'))
	first.waitFor(t, "is waiting for approval")
	for _, file := range []string{"cmdline", "environ"} {
		raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(first.process.Pid), file))
		require(t, err)
		if bytes.Contains(raw, n.token) {
			t.Fatalf("installer exposed the enrollment credential in %s", file)
		}
	}
	fingerprint := first.fingerprint(t)
	first.stop()
	n.expectNodePhase(t, "awaiting-result")
	other := &stackNode{s: n.s, name: "spent", dir: filepath.Join(n.s.dir, "spent")}
	retry := other.nodeCommand(t, config, false, append(bytes.Clone(n.token), '\n'))
	if retry.exit(t) != 2 || !bytes.Contains(retry.text(), []byte("enrollment was refused")) {
		t.Fatal("another installation was not refused after the grant was consumed")
	}
	other.expectNodePhase(t, "prepared")
	resumed := n.nodeCommand(t, "", false, nil)
	resumed.waitFor(t, "is waiting for approval")
	if resumed.fingerprint(t) != fingerprint {
		t.Fatal("the installer changed the CSR on resume")
	}
	n.approveCLI(t, n.agent, "sha256:"+fingerprint.String(), "")
	if resumed.exit(t) != 0 || !bytes.Contains(resumed.text(), []byte("local status enrolled ")) {
		t.Fatal("the approved installer did not publish an enrolled node")
	}
	if n.nodeCommand(t, "", false, nil).exit(t) != 0 {
		t.Fatal("a completed node could not be reopened without another token")
	}
	n.expectNodePhase(t, "enrolled")
}

func (n *stackNode) approveCLI(t *testing.T, id work.ID, fingerprint, receipt string) {
	t.Helper()
	scope := []string{"--org-id", n.org, "--enrollment-id", id.String()}
	var pending, approved server.EnrollmentStatus
	n.s.reviewCLI(append([]string{"enrollment", "show"}, scope...), "", &pending)
	if pending.Phase != "Pending" || pending.Fingerprint != fingerprint || pending.TargetRef.Kind != "Server" ||
		work.ID(pending.TargetRef.Uid) != n.server || pending.IdentityQuarantine != nil {
		t.Fatal("the pending request did not match the node")
	}
	args := append([]string{"enrollment", "approve"}, scope...)
	args = append(args, "--target-kind", "Server", "--target-id", n.server.String(), "--non-interactive", "--totp-stdin")
	if receipt != "" {
		args = append(args, "--return-request-file", receipt, "--trust-generation", "1")
	} else {
		args = append(args, "--fingerprint", fingerprint)
	}
	n.s.reviewCLI(args, n.s.owner.totp.code(t)+"\n", &approved)
	if approved.Phase != "Approved" || approved.Uid != pending.Uid || approved.Fingerprint != fingerprint {
		t.Fatal("the approved enrollment did not match the operator review")
	}
}

func (n *stackNode) startInstalled(t *testing.T, extraEnv ...string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(n.dir, "agent.env"))
	require(t, err)
	var env []string
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || len(value) < 2 || value[0] != '\'' || value[len(value)-1] != '\'' {
			t.Fatal("malformed installed EnvironmentFile")
		}
		env = append(env, key+"="+value[1:len(value)-1])
	}
	n.session = n.s.startAgent(t, n.name+" installed session", func(output io.Writer) (*os.Process, func() error, error) {
		return execargv.StartProductFixtureAgent(n.s.ctx, n.s.binary("codename-agent"), "https://"+n.s.gateway(), append(env, extraEnv...), output)
	})
}

func (n *stackNode) checkResourcesCLI(t *testing.T) {
	t.Helper()
	n.session.until(t, "the CLI to report a fresh workload sample", func() bool {
		var host server.Server
		n.s.reviewCLI([]string{"server", "show", n.server.String(), "--org-id", n.org}, "", &host)
		if work.ID(host.Metadata.Uid) != n.server || host.Status == nil || host.Status.Phase != server.CommonPhaseReady ||
			host.Status.LastSeenAt == nil || host.Status.Metrics == nil {
			return false
		}
		m := host.Status.Metrics
		return time.Since(m.ObservedAt) < 30*time.Second && m.CpuMillicores != nil && *m.CpuMillicores >= 0 &&
			m.MemoryBytes != nil && *m.MemoryBytes > 0 && m.DiskBytes != nil && *m.DiskBytes > 0
	})
}

func (n *stackNode) agentCLI(t *testing.T) server.Agent {
	t.Helper()
	var agent server.Agent
	n.s.reviewCLI([]string{"agent", "show", "--org-id", n.org, "--agent-id", n.agent.String()}, "", &agent)
	if agent.Status == nil || work.ID(agent.Metadata.Uid) != n.agent || work.ID(agent.Spec.TargetRef.Uid) != n.server {
		t.Fatal("agent show did not identify the installed node")
	}
	return agent
}

func (n *stackNode) returnCLI(t *testing.T, issuer ed25519.PrivateKey) {
	t.Helper()
	n.session.stop()
	previous := expireRoleCertificate(t, n, issuer, filepath.Join(n.dir, "node.pem"), 1)
	n.expectNodePhase(t, "return-required")
	n.startInstalled(t)
	receipt := filepath.Join(n.dir, "return-request.json")
	n.session.until(t, "the node to stage public return evidence", func() bool {
		_, err := os.Stat(receipt)
		return err == nil
	})
	data, err := os.ReadFile(receipt)
	require(t, err)
	var local struct {
		PreviousCertificate, CSRDigest string
		AgentID, TargetID              work.ID
	}
	require(t, json.Unmarshal(data, &local))
	if local.PreviousCertificate != previous.String() || local.AgentID != n.agent || local.TargetID != n.target {
		t.Fatal("the return receipt lost the previous identity")
	}
	var request work.ID
	fingerprint := "sha256:" + local.CSRDigest
	n.session.until(t, "a pending return with the local CSR", func() bool {
		var page server.EnrollmentStatusPage
		n.s.reviewCLI([]string{"enrollment", "list", "--org-id", n.org}, "", &page)
		for _, item := range page.Items {
			if item.Phase == "Pending" && item.Fingerprint == fingerprint && work.ID(item.TargetRef.Uid) == n.server {
				if request != (work.ID{}) || work.ID(item.Uid) == n.agent {
					t.Fatal("ambiguous return enrollment")
				}
				request = work.ID(item.Uid)
			}
		}
		return request != (work.ID{})
	})
	assertReturnGeneration(t, n, 1)
	n.approveCLI(t, request, fingerprint, receipt)
	n.session.until(t, "a checkpoint with the renewed identity", func() bool {
		var live bool
		require(t, n.s.admin.QueryRow(n.s.ctx, `SELECT EXISTS (SELECT FROM codename.agent_progress_checkpoints
WHERE org_id=$1 AND agent_id=$2 AND enrollment_generation=2 AND session_live_until>clock_timestamp())`,
			n.org, n.agent).Scan(&live))
		return live
	})
	assertReturnGeneration(t, n, 2)
	n.expectNodePhase(t, "enrolled")
	agent := n.agentCLI(t)
	if agent.Metadata.Generation != 2 || agent.Status.CertificateExpiresAt == nil || !agent.Status.CertificateExpiresAt.After(time.Now()) {
		t.Fatal("the same agent did not receive a current second-generation certificate")
	}
	n.checkResourcesCLI(t)
	t.Log("인증서 만료 후 별도 토큰 없이 같은 에이전트·배치 대상의 2세대 인증서와 연결 확인")
}

func (s *fullStack) checkConfirmationCLI(t *testing.T, plan server.ChangePlan) {
	t.Helper()
	env := s.clientEnvironment(s.owner.session)
	for _, confirmation := range [][]string{{"--yes"}, {"--confirm", "unrelated-node"}} {
		args := []string{"plan", "apply", plan.Metadata.Uid.String(), "--org", s.org,
			"--if-match", strconv.Quote(plan.Status.Digest), "--non-interactive", "--no-wait", "--totp-stdin", "-o", "json"}
		input := strings.NewReader("000000\n")
		var output, diag bytes.Buffer
		exit := clientbootstrap.Run(s.ctx, append(args, confirmation...), clientbootstrap.Options{
			ConfigDir: filepath.Join(t.TempDir(), "config"), Stdin: input, Stdout: &output, Stderr: &diag,
			Getenv: func(key string) string { return env[key] },
		})
		if exit != 2 || input.Len() != 7 || !bytes.Contains(output.Bytes(), []byte("E-CLI-001")) {
			t.Fatal("destructive apply did not require the reviewed name before MFA")
		}
	}
}

func (n *stackNode) retirementPlan(t *testing.T, blocked bool) server.ChangePlan {
	t.Helper()
	var host server.Server
	n.s.reviewCLI([]string{"server", "show", n.server.String(), "--org-id", n.org}, "", &host)
	if work.ID(host.Metadata.Uid) != n.server || host.Metadata.Name != n.name {
		t.Fatal("retirement addressed a different server")
	}
	plan := n.s.nodePlanCLI(t, "server", "remove", n.server.String(), "--name", n.name)
	live := slices.ContainsFunc(plan.Status.Diff, func(item server.PlanDifference) bool {
		return strings.Contains(item.Path, "live-agent")
	})
	if live != blocked || !plan.Status.Irreversible || work.ID(plan.Spec.SubjectRef.Uid) != n.server ||
		plan.Status.BaseGeneration != int(host.Metadata.Generation) {
		t.Fatal("retirement did not reflect the server's live agent")
	}
	return plan
}

func (n *stackNode) retireCLI(t *testing.T) {
	t.Helper()
	s := n.s
	n.retirementPlan(t, true)
	// Controls that retirement must neither remove nor replace.
	value := fresh("retirement-value")
	s.canary("retention check", []byte(value))
	s.planApply(t, "/api/v1/organizations/"+s.org+"/secret-refs/value/plan", map[string]any{
		"key": "NODE_RETENTION", "purpose": "runtime", "value": value, "baseGeneration": 0,
	})
	_, err := n.daemon.Docker(s.ctx, "volume", "create", "node-retained")
	require(t, err)
	var before, after server.SecretRefPage
	secrets := []string{"secret", "list", "--org-id", s.org}
	s.reviewCLI(secrets, "", &before)
	inventory := n.engineState(t)
	agent := n.agentCLI(t)
	revoke := s.nodePlanCLI(t, "agent", "revoke", "--agent-id", n.agent.String(), "--server-id", n.server.String())
	if !revoke.Status.Irreversible || work.ID(revoke.Spec.SubjectRef.Uid) != n.agent || !n.session.running() ||
		revoke.Status.BaseGeneration != int(agent.Metadata.Generation) {
		t.Fatal("agent revocation did not review the live identity")
	}
	s.checkConfirmationCLI(t, revoke)
	s.applyNodeCLI(t, revoke, n.agent.String(), true)
	var revoked time.Time
	require(t, s.admin.QueryRow(s.ctx, `SELECT revoked_at FROM codename.agents WHERE org_id=$1 AND id=$2`,
		n.org, n.agent).Scan(&revoked))
	n.session.waitFor(t, "agent stream ended code=permission_denied")
	elapsed := time.Since(revoked)
	if elapsed < 0 || elapsed > time.Minute {
		t.Fatalf("revoked session shutdown took %s", elapsed)
	}
	n.session.stop()
	if n.agentCLI(t).Status.Phase != server.CommonPhaseDecommissioned {
		t.Fatal("agent show did not report revocation")
	}
	remove := n.retirementPlan(t, false)
	s.checkConfirmationCLI(t, remove)
	s.applyNodeCLI(t, remove, n.name, true)
	var host server.Server
	s.reviewCLI([]string{"server", "show", n.server.String(), "--org-id", s.org}, "", &host)
	if host.Status == nil || host.Status.Phase != server.CommonPhaseDecommissioned {
		t.Fatal("server show did not report decommissioning")
	}
	s.reviewCLI(secrets, "", &after)
	if len(before.Items) != 1 || !reflect.DeepEqual(before, after) || !slices.Equal(inventory, n.engineState(t)) {
		t.Fatal("retirement changed unrelated runtime resources or secret metadata")
	}
	s.checkRetirementAudit(t, revoke.Metadata.Uid, remove.Metadata.Uid)
	t.Logf("CLI 폐기 승인 후 %s에 온라인 권한 종료, 서버 해제 후 볼륨·시크릿 보존과 감사 기록 확인", elapsed)
}

func (s *fullStack) checkRetirementAudit(t *testing.T, revoke, remove server.UID) {
	t.Helper()
	var revocations, applies server.AuditEntryPage
	s.reviewCLI([]string{"audit", "list", "--org-id", s.org, "--action", "agent.revoke"}, "", &revocations)
	s.reviewCLI([]string{"audit", "list", "--org-id", s.org, "--action", "applyChangePlan"}, "", &applies)
	if len(revocations.Items) != 1 || revocations.Items[0].Result != "allowed" {
		t.Fatal("missing agent revocation audit")
	}
	var revoked, removed bool
	for _, item := range applies.Items {
		if item.Result != "allowed" || item.PlanRef == nil {
			continue
		}
		switch *item.PlanRef {
		case revoke:
			revoked = item.RequestId == revocations.Items[0].RequestId
		case remove:
			removed = true
		}
	}
	if !revoked || !removed {
		t.Fatal("the retirement audit did not bind both reviewed plans to their decisions")
	}
}
