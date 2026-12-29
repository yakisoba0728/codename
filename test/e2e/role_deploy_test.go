//go:build linux && deploy && integration

package e2e

import (
	"bytes"
	"cmp"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	clientbootstrap "github.com/codename-dev/codename/internal/client/bootstrap"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/requestproof"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func newRoleDeploy(t *testing.T, s *fullStack, tenants ...*deployTenant) ed25519.PrivateKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require(t, err)
	t.Cleanup(func() { clear(private) })
	keys := make([]deployRegistryTrust, 0, len(tenants))
	for _, tenant := range tenants {
		keys = append(keys, deployRegistryTrust{parseID(t, tenant.stack.org), tenant.registry, 1, public})
	}
	s.configureDeployIntake(t, keys)
	for _, tenant := range tenants {
		tenant.stack.api = s.api
		tenant.owner.api = s.api
	}
	return private
}

func (r *deployTenant) runningOn(t *testing.T, node *stackNode) []container.Summary {
	t.Helper()
	engine, err := node.daemon.NewClient()
	require(t, err)
	defer func() { require(t, engine.Close()) }()
	list, err := engine.ContainerList(t.Context(), client.ContainerListOptions{
		Filters: client.Filters{}.Add("label", "codename.example/application="+r.application).Add("status", "running"),
	})
	require(t, err)
	return slices.DeleteFunc(list.Items, func(item container.Summary) bool {
		return item.Labels["codename.example/uplink-resource"] != ""
	})
}

func (r *deployTenant) assertRunningDigest(t *testing.T, digest string) {
	t.Helper()
	rows := r.runningOn(t, r.node)
	if len(rows) != 1 {
		t.Fatalf("expected one running workload at %s, found %d", digest, len(rows))
	}
	engine, err := r.node.daemon.NewClient()
	require(t, err)
	defer func() { require(t, engine.Close()) }()
	origin := cmp.Or(r.registryEndpoint, r.stack.registryOrigin())
	ref := strings.TrimPrefix(origin, "https://") + "/" + r.repository + "@" + digest
	image, err := engine.ImageInspect(t.Context(), ref)
	require(t, err)
	if rows[0].ImageID != image.ID || rows[0].Labels["codename.example/digest"] != strings.TrimPrefix(digest, "sha256:") {
		t.Fatalf("expected one running workload at %s, found image %s with digest label %q", digest, rows[0].ImageID,
			rows[0].Labels["codename.example/digest"])
	}
}

func TestE2E10(t *testing.T) {
	s := startFullStack(t, prepareDeployStack)
	r := prepareDeployTenant(t, s, "e2e/role-secret")
	key := newRoleDeploy(t, s, r)
	layout, digest := s.deployImage(t)
	daemon := s.daemons()[0]
	r.publishImage(t, layout, digest, "workload", key)
	r.connectRegistry(t, daemon)
	r.node = s.enrollNode(t, "runtime-secret-node", daemon)
	r.declareApp(t, r.node)
	r.submitArtifact(t, digest)
	require(t, s.admin.QueryRow(s.ctx, `SELECT id::text FROM codename.placements
WHERE org_id=$1 AND application_id=$2 AND name='default'`, s.org, r.application).Scan(&r.placement))

	const env = "RUNTIME_TEST_TOKEN"
	var secretRef string
	var priorContainer, priorRevision string
	for i, mode := range []server.SecretBindingPlanDelivery{"file", "compat"} {
		canary := rand.Text()
		s.canary(fmt.Sprintf("runtime secret v%d", i+1), []byte(canary))
		op := s.planApply(t, r.orgPath()+"/secret-refs/value/plan", map[string]any{
			"key": env, "purpose": "runtime", "value": canary, "baseGeneration": i,
		})
		s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
		require(t, s.admin.QueryRow(s.ctx, `SELECT id::text FROM codename.secret_refs WHERE org_id=$1 AND secret_key=$2`, s.org, env).Scan(&secretRef))
		bind := s.planApply(t, r.orgPath()+"/secret-refs/"+secretRef+"/bind/plan", server.SecretBindingPlan{
			ApplicationRef: server.UID(parseID(t, r.application)), BaseGeneration: r.appGeneration(t), Key: env,
			Delivery: mode, Service: "web", Version: i + 1,
		})
		s.waitProductOperation(t, bind.Metadata.Uid, server.OperationPhaseSucceeded)
		if mode == "file" {
			op = r.releaseAfterMissedDelivery(t, digest)
		} else {
			op = r.releaseImage(t, digest)
		}
		s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
		r.checkRuntimeDeliveryOrder(t, op.Metadata.Uid, env, secretRef, i+1, mode == "compat")
		container, revision := r.checkRuntimeSecret(t, env, canary, string(mode))
		r.checkSecretRevisionReplaced(t, priorContainer, priorRevision, revision)
		priorContainer, priorRevision = container, revision
	}

	secretPath := r.orgPath() + "/secret-refs/" + secretRef
	var meta server.SecretRef
	decode(t, r.owner.get(t, "read rotated metadata", secretPath), http.StatusOK, "rotated secret", &meta)
	op := s.planApply(t, secretPath+"/revoke/plan", map[string]any{"baseGeneration": meta.Metadata.Generation})
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
	var afterRevoke server.SecretRef
	decode(t, r.owner.get(t, "read revoked metadata", secretPath), http.StatusOK, "revoked secret", &afterRevoke)
	if afterRevoke.Status == nil || afterRevoke.Status.Version != nil {
		t.Fatal("revoked secret still has a current usable version")
	}
	var revoked int
	require(t, s.admin.QueryRow(s.ctx, `SELECT count(*) FROM codename.secret_versions WHERE org_id=$1 AND secret_id=$2 AND revoked_at IS NOT NULL`,
		s.org, secretRef).Scan(&revoked))
	if revoked != 2 {
		t.Fatalf("revoked runtime versions=%d, want both staged values revoked", revoked)
	}
	// Reset the desired binding through the same declaration surface used to manage the app.
	s.applyDeclarationGeneration(t, r.environment, "Application", "deploy-app", r.appSpec(), r.appGeneration(t))
	op = r.releaseImage(t, digest)
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
	_, revision := r.checkRuntimeSecret(t, env, "", "")
	r.checkSecretRevisionReplaced(t, priorContainer, priorRevision, revision)
	op = s.planApply(t, r.appPath()+"/restart/plan", map[string]any{"baseGeneration": r.appGeneration(t), "placementRef": r.placement})
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
	_, restarted := r.checkRuntimeSecret(t, env, "", "")
	if revision != restarted {
		t.Fatal("재시작이 폐기 뒤 리비전을 바꿨습니다")
	}
	r.upgradeRuntimeSecretAgent(t)
	_, upgraded := r.checkRuntimeSecret(t, env, "", "")
	if upgraded != revision {
		t.Fatal("에이전트 업그레이드가 실행 중인 앱 리비전을 바꿨습니다")
	}
	for _, path := range []string{r.appPath(), r.appPath() + "/logs", r.environment + "/spec/export", r.orgPath() + "/secret-refs"} {
		reply := r.owner.get(t, "scan the released surface for runtime canaries", path)
		decode(t, reply, http.StatusOK, "secret redaction control", nil)
		if leaks := s.leaksIn("API response", reply.body); len(leaks) != 0 {
			t.Fatalf("secret canaries appeared on %v", leaks)
		}
	}
	assertRoleCanaries(t, s)
	r.checkRuntimeReceiptCanaries(t)
}

// Let the first signed delivery expire offline. Until a new journal proof
// arrives neither an automatic reissue nor a human retry is justified.
func (r *deployTenant) releaseAfterMissedDelivery(t *testing.T, digest string) server.Operation {
	t.Helper()
	s, n := r.stack, r.node
	session := n.sessionID(t)
	if session == "" {
		t.Fatal("runtime secret node has no active session")
	}
	n.session.stop()
	op := r.releaseImage(t, digest)
	id := op.Metadata.Uid.String()
	held := s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseHeld)
	if held.Status.Reason == nil || *held.Status.Reason != server.OperationStatusReasonResultUnknown {
		t.Fatalf("missed delivery was held for %v", held.Status.Reason)
	}
	var first work.StepNumber
	require(t, s.admin.QueryRow(t.Context(), `
SELECT i.step_no FROM codename.step_signing_intents i JOIN codename.signed_envelopes USING (org_id,operation_id,step_no,sequence_no)
WHERE i.org_id=$1 AND i.operation_id=$2 AND i.authorized_action='DeliverSecret' AND i.delivery_purpose='runtime'
  AND i.attempt=1 AND i.expires_at<statement_timestamp()
  AND NOT EXISTS (SELECT FROM codename.work_receipts WHERE org_id=$1 AND operation_id=$2)
  AND (SELECT count(*) FROM codename.step_signing_intents WHERE org_id=$1 AND operation_id=$2)=1`, s.org, id).Scan(&first))
	next, ok := work.NextDockerSecretStep(first)
	if !ok {
		t.Fatal("missing first runtime delivery step")
	}
	reply := s.api.call(t, http.MethodPost, "/api/v1/operations/"+id+"/resolve-held/plan", s.owner.session,
		map[string]any{"baseGeneration": held.Metadata.Generation, "resolution": "retry", "reason": "no journal proof yet"}, idempotent())
	refused(t, reply, http.StatusUnprocessableEntity, "E-REQ-006")

	s.wait("original dispatch to finish on the held operation", "worker", func() bool {
		var drained bool
		require(t, s.admin.QueryRow(t.Context(), `SELECT count(*)>0 AND bool_and(finalized_at IS NOT NULL)
FROM codename_queue.river_job WHERE kind='operation.step' AND args->>'operation_id'=$1`, id).Scan(&drained))
		return drained
	})
	n.startWorkload(t)
	n.session.until(t, "automatic runtime delivery after journal confirmation", func() bool {
		var resumed bool
		require(t, s.admin.QueryRow(t.Context(), `
SELECT EXISTS (
  SELECT FROM codename.step_signing_intents old
  JOIN codename.step_signing_intents fresh USING (org_id,operation_id,agent_id,target_id,enrollment_generation,trust_generation,
    delivery_secret_version_id,delivery_key_id)
  JOIN codename.agent_progress_checkpoints c USING (org_id,agent_id,enrollment_generation,trust_generation)
  JOIN codename.work_receipts r ON (r.org_id,r.operation_id,r.step_no,r.sequence_no)=(fresh.org_id,fresh.operation_id,fresh.step_no,fresh.sequence_no)
  WHERE old.org_id=$1 AND old.operation_id=$2 AND old.step_no=$3 AND fresh.step_no=$4 AND fresh.attempt=1
    AND c.active_session_id<>$5 AND c.journal_proven_at>old.expires_at+interval '5 seconds'
    AND r.phase='Completed' AND r.result_code IS NULL
    AND NOT EXISTS (SELECT FROM codename.work_receipts WHERE org_id=$1 AND operation_id=$2 AND step_no=$3)
    AND NOT EXISTS (SELECT FROM codename.operations WHERE org_id=$1 AND subject_id=$2 AND action='planResolveHeldOperation')
)`, s.org, id, first, next, session).Scan(&resumed))
		return resumed
	})
	return op
}

func (r *deployTenant) checkRuntimeSecret(t *testing.T, key, value, mode string) (id, revision string) {
	t.Helper()
	rows := r.runningOn(t, r.node)
	if len(rows) != 1 {
		t.Fatalf("expected one running Docker workload, found %d", len(rows))
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
	if value == "" {
		digest = "absent"
	}
	out, err := r.node.daemon.Docker(t.Context(), "exec", "-e", "CN_E2E_SECRET_PROBE_NAME="+key,
		"-e", "CN_E2E_SECRET_PROBE_RESULT="+digest, "-e", "CN_E2E_SECRET_PROBE_MODE="+mode,
		rows[0].ID, "/responder", "-test.run=^TestInspectWorkloadSecret$")
	if err != nil {
		t.Fatalf("runtime secret probe: %s: %s", redacted(err.Error()), redacted(out))
	}
	inspect, err := r.node.daemon.Docker(t.Context(), "inspect", rows[0].ID)
	require(t, err)
	logs, err := r.node.daemon.Docker(t.Context(), "logs", rows[0].ID)
	require(t, err)
	leaks := append(r.stack.leaksIn("Docker inspect", []byte(inspect)), r.stack.leaksIn("workload logs", []byte(logs))...)
	if len(leaks) != 0 {
		t.Fatalf("secret canaries appeared on %v", leaks)
	}
	return rows[0].ID, rows[0].Labels["codename.example/revision"]
}

func (r *deployTenant) checkSecretRevisionReplaced(t *testing.T, oldContainer, oldRevision, current string) {
	t.Helper()
	if current == "" || current == oldRevision {
		t.Fatal("시크릿 변경 뒤 새 리비전이 실행되지 않았습니다")
	}
	if oldContainer != "" {
		out, err := r.node.daemon.Docker(t.Context(), "inspect", oldContainer)
		if err == nil || !strings.Contains(strings.ToLower(out+" "+err.Error()), "no such") {
			t.Fatal("교체 전 컨테이너가 제거되지 않았습니다")
		}
	}
}

func (r *deployTenant) checkRuntimeDeliveryOrder(t *testing.T, operation server.UID, name, secret string, number int, compat bool) {
	t.Helper()
	var deliver, ensure int32
	var input []byte
	var version string
	var deliveredBeforeEnsure bool
	require(t, r.stack.admin.QueryRow(t.Context(), `
SELECT d.step_no,e.step_no,e.canonical_input,d.delivery_secret_version_id::text,wr.committed_at<=signed.signed_at
FROM codename.step_signing_intents d
JOIN codename.secret_versions v ON (v.org_id,v.id)=(d.org_id,d.delivery_secret_version_id)
JOIN codename.work_receipts wr ON (wr.org_id,wr.operation_id,wr.step_no,wr.sequence_no)=(d.org_id,d.operation_id,d.step_no,d.sequence_no)
JOIN codename.step_signing_intents e ON (e.org_id,e.operation_id,e.target_id,e.agent_id)=(d.org_id,d.operation_id,d.target_id,d.agent_id)
JOIN codename.signed_envelopes signed ON (signed.org_id,signed.operation_id,signed.step_no,signed.sequence_no)=(e.org_id,e.operation_id,e.step_no,e.sequence_no)
JOIN codename.work_receipts applied ON (applied.org_id,applied.operation_id,applied.step_no,applied.sequence_no)=(e.org_id,e.operation_id,e.step_no,e.sequence_no)
WHERE d.org_id=$1 AND d.operation_id=$2 AND d.authorized_action='DeliverSecret' AND d.delivery_purpose='runtime'
  AND v.secret_id=$3 AND v.version_no=$4 AND wr.phase='Completed' AND wr.result_code IS NULL
  AND e.authorized_action='EnsureRevision' AND applied.phase='Completed' AND applied.result_code IS NULL`,
		r.stack.org, operation.String(), secret, number).Scan(&deliver, &ensure, &input, &version, &deliveredBeforeEnsure))
	consumer, _, ok := work.ParseDockerSecretStep(work.StepNumber(deliver))
	if !ok || consumer != work.StepNumber(ensure) || !deliveredBeforeEnsure {
		t.Fatal("같은 배포에 결속한 전달 영수증 뒤에만 실행 서명이 발급되어야 합니다")
	}
	signed, err := agentwire.DecodeEnvelopeInput(input)
	require(t, err)
	refs := signed.GetEnsureRevision().GetSecrets()
	if len(refs) != 1 || refs[0].GetVersionId() != version || refs[0].GetKey() != name ||
		(refs[0].GetDelivery().String() == "SECRET_DELIVERY_MODE_COMPAT") != compat {
		t.Fatal("실행 서명이 검토한 시크릿 버전과 모드를 포함하지 않습니다")
	}
}

func (r *deployTenant) checkRuntimeReceiptCanaries(t *testing.T) {
	t.Helper()
	for _, raw := range r.stack.credentials() {
		if len(raw) == 0 {
			continue
		}
		var leaks int
		require(t, r.stack.admin.QueryRow(t.Context(), `
SELECT count(*) FROM (
    SELECT canonical_input AS value FROM codename.step_signing_intents WHERE org_id=$1
    UNION ALL SELECT report_signing_bytes FROM codename.work_receipts WHERE org_id=$1
    UNION ALL SELECT convert_to(safe_evidence::text,'UTF8') FROM codename.work_receipts WHERE org_id=$1
    UNION ALL SELECT ciphertext FROM codename.secret_payloads WHERE org_id=$1
    UNION ALL SELECT convert_to(immutable_spec::text,'UTF8') FROM codename.revisions WHERE org_id=$1
) surfaces WHERE position($2::bytea in value)>0`, r.stack.org, raw).Scan(&leaks))
		if leaks != 0 {
			t.Fatal("시크릿 카나리가 저장된 입력, 영수증 또는 암호문에 나타났습니다")
		}
	}
}

func TestE2E15(t *testing.T) {
	s := startFullStack(t, prepareDeployStack)
	// The node's runtime log spool is the smallest the agent accepts, so the disconnect outlasts it.
	s.workloadLogBytes = 64 << 10
	logsFrom := time.Now().Add(-time.Minute)
	victim := s.deployVictim(t)
	own := prepareDeployTenant(t, s, "e2e/role-concurrent")
	other := prepareDeployTenant(t, victim, "e2e/role-independent")
	key := newRoleDeploy(t, s, own, other)
	// 1. Both organizations deploy the marker fixture, which numbers its stdout and stderr lines.
	layout, original := s.deployImageVariant(t, "marker")
	nodes := s.daemons()
	own.deploy(t, nodes[0], layout, original, key)
	other.deploy(t, nodes[1], layout, original, key)
	layout, next := s.deployImageVariant(t, "marker-next")
	for _, tenant := range []*deployTenant{own, other} {
		tenant.publishImage(t, layout, next, "concurrent", key)
		tenant.submitArtifact(t, next)
	}
	before := own.waitMarkers(t, logsFrom, "the first container's lines before the disconnect", func(view markerView) bool {
		return len(view.hosts("marker")) == 1 && len(view.lines) >= 8
	})
	before.assertOrdered(t, s)
	own.followMarkers(t, before)
	first := before.hosts("marker")[0]

	// 2. The node stops; the next release is accepted and holds the application.
	firstSession := own.node.sessionID(t)
	if firstSession == "" {
		t.Fatal("the workload gateway session did not register its checkpoint")
	}
	stoppedAt := time.Now()
	own.node.session.stop()
	oldEngine := own.node.engineState(t)
	queued := own.releaseImage(t, next)
	independent := other.releaseImage(t, next)
	hidden(t, s.api.call(t, http.MethodGet, other.appPath(), s.owner.session, nil, nil))
	path := "/api/v1/operations/" + queued.Metadata.Uid.String()
	// Release acceptance advances the application generation after apply returns.
	own.waitReleaseAccepted(t, queued)
	refused(t, own.applyRelease(t, next), http.StatusConflict, "E-RES-002")

	// 3. The cancellation review binds the target's phase and start, so it is planned only after the worker
	// leased the first step. A step signed for the stopped node has no result, so the target is held.
	own.waitOperationStarted(t, queued)
	cancel := s.planApply(t, path+"/cancel/plan", map[string]any{"baseGeneration": queued.Metadata.Generation})
	s.waitProductOperation(t, cancel.Metadata.Uid, server.OperationPhaseSucceeded)
	held := s.waitProductOperation(t, queued.Metadata.Uid, server.OperationPhaseHeld)
	if held.Status.Reason == nil || *held.Status.Reason != server.OperationStatusReasonResultUnknown {
		t.Fatalf("the cancelled operation was held for %v, want result-unknown", held.Status.Reason)
	}
	heldAt := time.Now()

	// 4. While held the application takes no new release and the hold is not cancelled again. The other
	// organization keeps its progress.
	refused(t, own.applyRelease(t, next), http.StatusConflict, "E-RES-002")
	again := s.api.call(t, http.MethodPost, path+"/cancel/plan", s.owner.session,
		map[string]any{"baseGeneration": held.Metadata.Generation}, idempotent())
	refused(t, again, http.StatusConflict, "E-PLAN-003")
	victim.waitProductOperation(t, independent.Metadata.Uid, server.OperationPhaseSucceeded)

	// 5. The node returns with a new session and records its journal head; the hold remains.
	// The fixture writes ten numbered records per second. Even a fast
	// independent release must leave more than one 32 KiB snapshot behind.
	time.Sleep(time.Until(stoppedAt.Add(35 * time.Second)))
	reconnectAt := time.Now()
	own.node.startWorkload(t)
	own.node.session.until(t, "fresh gateway session after reconnect", func() bool {
		current := own.node.sessionID(t)
		return current != "" && current != firstSession
	})
	own.node.waitJournalHead(t, heldAt)
	held = own.readOperation(t, queued)
	if held.Status == nil || held.Status.Phase != server.OperationPhaseHeld {
		t.Fatal("the reconnect settled the hold without a person's resolution")
	}

	// 6. A person skips the unaccepted step with fresh MFA and the cancellation completes without effect.
	approver := s.seedHuman(t, "e2e-approver@example.test", s.org, "")
	resolve := s.resolveHeldSkip(t, approver, path, held)
	s.waitProductOperation(t, resolve.Metadata.Uid, server.OperationPhaseSucceeded)
	s.waitProductOperation(t, queued.Metadata.Uid, server.OperationPhaseCancelled)
	if !slices.Equal(oldEngine, own.node.engineState(t)) {
		t.Fatal("the cancelled operation changed the disconnected workload engine")
	}

	// 7. The application takes the next release again.
	resumed := own.releaseImage(t, next)
	s.waitProductOperation(t, resumed.Metadata.Uid, server.OperationPhaseSucceeded)
	for _, tenant := range []*deployTenant{own, other} {
		tenant.assertRunningDigest(t, next)
	}
	for _, op := range []server.Operation{queued, resumed} {
		own.assertNoWorkRetry(t, op)
	}

	// 10. The operation stream shows the hold and its end.
	stream := own.owner.get(t, "read own cancelled operation stream", path+"/stream")
	decode(t, stream, http.StatusOK, "cancel stream", nil)
	for _, phase := range []string{"Held", "Cancelled"} {
		if !bytes.Contains(stream.body, []byte(phase)) {
			t.Fatalf("operation stream did not contain the %s phase", phase)
		}
	}

	// 8 and 9. The workload's own lines from before, during and after the disconnect are in order without
	// duplicates. The disconnect outlasted the node's spool, so a spool-limit gap precedes lines that continue.
	view := own.waitMarkers(t, logsFrom, "the lines after the disconnect and the spool-limit gap", func(view markerView) bool {
		return len(view.hosts("marker-next")) == 1 && view.spoolLimitGaps() > 0 && view.between(first, reconnectAt, time.Now()) > 0
	})
	view.assertOrdered(t, s)
	if view.between(first, logsFrom, stoppedAt) == 0 || view.between(first, stoppedAt, reconnectAt) == 0 {
		t.Fatal("the logs lack the first container's lines from before or during the disconnect")
	}
	if !view.continuesAfterDrop(first) {
		t.Fatal("the first container's lines did not continue after the range the spool limit dropped")
	}
	hidden(t, own.owner.get(t, "reject cross-organization workload logs", other.appPath()+"/logs"))
	assertRoleCanaries(t, s)
}

// followMarkers runs the shipped CLI entry point against a closed window
// of actual Engine output, forcing it to resume through several pages of
// two records each. The REST and CLI views must agree line for line.
func (r *deployTenant) followMarkers(t *testing.T, before markerView) {
	t.Helper()
	project, environment, ok := strings.Cut(strings.TrimPrefix(r.environment, r.orgPath()+"/projects/"), "/environments/")
	if !ok {
		t.Fatal("missing environment path")
	}
	var stdout, diagnostics bytes.Buffer
	env := r.stack.clientEnvironment(r.owner.token)
	options := clientbootstrap.Options{ConfigDir: filepath.Join(t.TempDir(), "config"), Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &diagnostics,
		Getenv: func(name string) string { return env[name] }}
	start := before.lines[0].at.Add(-time.Millisecond)
	until := before.lines[6].at
	args := []string{"app", "logs", r.application, "--org-id", r.stack.org, "--project-id", project, "--environment-id", environment,
		"--service", "web", "--follow", "--limit", "2", "--from", start.UTC().Format(time.RFC3339Nano), "--until", until.UTC().Format(time.RFC3339Nano)}
	if exit := clientbootstrap.Run(t.Context(), args, options); exit != 0 {
		t.Fatalf("app logs --follow exited %d: %s", exit, redacted(diagnostics.Bytes()))
	}
	records := bytes.Split(bytes.TrimSpace(stdout.Bytes()), []byte("\n"))
	var end server.StreamEnd
	require(t, json.Unmarshal(records[len(records)-1], &end))
	if end.Reason != "complete" || len(records) < 5 {
		t.Fatalf("follow returned %d records, end %s", len(records), end.Reason)
	}
	before.assertFollowRecords(t, records[:len(records)-1], start, until)
}

// REST separates gaps from log lines. The CLI interleaves them, including
// gaps caused by filling the spool before the first grant.
func (before markerView) assertFollowRecords(t *testing.T, records [][]byte, start, until time.Time) {
	t.Helper()
	var lines []server.LogRecord
	var gaps []server.GapRecord
	for i, raw := range records {
		var item server.LogRecord
		require(t, json.Unmarshal(raw, &item))
		if item.Cursor == "" || item.At.Before(start) || !item.At.Before(until) {
			t.Fatalf("CLI record %d has no cursor or lies outside the requested window", i)
		}
		switch item.Kind {
		case "log":
			lines = append(lines, item)
		case "gap":
			var gap server.GapRecord
			require(t, json.Unmarshal(raw, &gap))
			gaps = append(gaps, gap)
		default:
			t.Fatalf("unexpected CLI record kind %q", item.Kind)
		}
	}
	var expected []server.GapRecord
	for _, gap := range before.gaps {
		if !gap.At.Before(start) && gap.At.Before(until) {
			expected = append(expected, gap)
		}
	}
	if !slices.EqualFunc(gaps, expected, func(a, b server.GapRecord) bool {
		return a.At.Equal(b.At) && a.Reason == b.Reason
	}) {
		t.Fatalf("CLI gaps differ from the REST history (CLI %d, REST %d)", len(gaps), len(expected))
	}
	before.assertFollowLines(t, lines, start, until)
}

func (before markerView) assertFollowLines(t *testing.T, lines []server.LogRecord, start, until time.Time) {
	t.Helper()
	index := 0
	for _, m := range before.lines {
		if m.at.Before(start) || !m.at.Before(until) {
			continue
		}
		if index >= len(lines) {
			t.Fatal("CLI omitted a log line")
		}
		item := lines[index]
		want := fmt.Sprintf("[%s] codename-marker %s %s %d %s", m.stream, m.variant, m.host, m.seq, m.stream)
		if item.Entry.Text != want || !item.At.Equal(m.at) {
			t.Fatalf("CLI record %d does not match the REST history", index)
		}
		index++
	}
	if index != len(lines) {
		t.Fatalf("CLI returned %d lines for %d markers", len(lines), index)
	}
}

func TestFollowMarkersIncludesWindowGaps(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	until := start.Add(2 * time.Second)
	view := markerView{
		lines: []marker{
			{variant: "marker", host: "a", stream: "stdout", seq: 1, at: start},
			{variant: "marker", host: "a", stream: "stdout", seq: 3, at: start.Add(time.Second)},
		},
		gaps: []server.GapRecord{
			{At: start.Add(-time.Second), Reason: "retention"},
			{At: start, Reason: "spool-limit"},
			{At: until, Reason: "spool-limit"},
		},
	}
	view.assertFollowRecords(t, [][]byte{
		[]byte(`{"kind":"log","at":"2026-01-01T00:00:00Z","cursor":"a","entry":{"text":"[stdout] codename-marker marker a 1 stdout"}}`),
		[]byte(`{"kind":"gap","at":"2026-01-01T00:00:00Z","cursor":"b","reason":"spool-limit"}`),
		[]byte(`{"kind":"log","at":"2026-01-01T00:00:01Z","cursor":"c","entry":{"text":"[stdout] codename-marker marker a 3 stdout"}}`),
	}, start, until)
}

// marker is one numbered line of the marker fixture, as the logs API returned it.
type marker struct {
	variant, host, stream string
	seq                   int
	at                    time.Time
}

type markerView struct {
	lines []marker
	gaps  []server.GapRecord
}

// appMarkers reads the application's log history since from, page by page, in stream order.
func (r *deployTenant) appMarkers(t *testing.T, from time.Time) markerView {
	t.Helper()
	var view markerView
	query := url.Values{"limit": {"1000"}, "from": {from.UTC().Format(time.RFC3339Nano)}}
	for range 64 {
		var page server.LogPage
		decode(t, r.owner.get(t, "read own workload logs", r.appPath()+"/logs?"+query.Encode()), http.StatusOK, "own logs", &page)
		for _, item := range page.Items {
			fields := strings.Fields(item.Entry.Text)
			if len(fields) != 6 || fields[1] != "codename-marker" {
				continue
			}
			if fields[0] != "["+fields[5]+"]" || item.At.IsZero() || !bool(item.Entry.Untrusted) ||
				item.Stream == nil || *item.Stream != "runtime" || item.Service == nil || *item.Service != "web" {
				t.Fatalf("incorrect Docker channel, time or trust marker: %v", item)
			}
			seq, err := strconv.Atoi(fields[4])
			require(t, err)
			view.lines = append(view.lines, marker{variant: fields[2], host: fields[3], seq: seq, stream: fields[5], at: item.At})
		}
		if page.Gaps != nil {
			view.gaps = append(view.gaps, *page.Gaps...)
		}
		if !page.Truncated || page.Cursor == nil {
			return view
		}
		query.Set("cursor", *page.Cursor)
	}
	t.Fatal("the log history did not end within 64 pages")
	return view
}

func (r *deployTenant) waitMarkers(t *testing.T, from time.Time, what string, done func(markerView) bool) markerView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		view := r.appMarkers(t, from)
		if done(view) {
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("the workload logs did not show %s: %d lines, %d gaps, hosts %v", what, len(view.lines), len(view.gaps),
				view.hosts(""))
		}
		time.Sleep(2 * time.Second)
	}
}

// hosts lists the containers whose lines the view holds, for one fixture variant or for all.
func (v markerView) hosts(variant string) []string {
	var hosts []string
	for _, line := range v.lines {
		if (variant == "" || line.variant == variant) && !slices.Contains(hosts, line.host) {
			hosts = append(hosts, line.host)
		}
	}
	return hosts
}

func (v markerView) spoolLimitGaps() int {
	count := 0
	for _, gap := range v.gaps {
		if gap.Reason == "spool-limit" {
			count++
		}
	}
	return count
}

// between counts the container's lines written in [from, until).
func (v markerView) between(host string, from, until time.Time) int {
	count := 0
	for _, line := range v.lines {
		if line.host == host && !line.at.Before(from) && line.at.Before(until) {
			count++
		}
	}
	return count
}

// Every missing sequence number on either stream must be covered by the
// worker's dropped offsets. Replays may not duplicate or reorder any line.
func (v markerView) assertOrdered(t *testing.T, s *fullStack) {
	t.Helper()
	// Startup can also fill the spool before the first grant. A gap at
	// offset zero has no preceding log to establish its application scope.
	var lost, visible int
	require(t, s.admin.QueryRow(t.Context(), `SELECT coalesce(sum(end_offset - start_offset),0),
		count(*) FILTER (WHERE start_offset > 0)
		FROM codename.log_gaps WHERE org_id=$1 AND reason='spool-limit'`, s.org).Scan(&lost, &visible))
	t.Logf("received %d markers, worker dropped %d lines in %d attributable gaps plus any initial loss", len(v.lines), lost, visible)
	if got := v.spoolLimitGaps(); got != visible {
		t.Fatalf("REST showed %d spool gaps, worker committed %d attributable gaps", got, visible)
	}
	last := map[string]int{}
	streams := map[string]bool{}
	missing := 0
	for _, line := range v.lines {
		key := line.host + "/" + line.stream
		if line.seq <= last[key] {
			t.Fatalf("%s line %d arrived after line %d: out of order or duplicated", key, line.seq, last[key])
		}
		missing += line.seq - last[key] - 1
		last[key], streams[line.stream] = line.seq, true
	}
	if missing != lost {
		t.Fatalf("marker sequences skipped %d lines, worker recorded %d dropped offsets", missing, lost)
	}
	if !streams["stdout"] || !streams["stderr"] {
		t.Fatalf("the logs lack a stream of the workload: %v", streams)
	}
}

// continuesAfterDrop holds when the container's stdout skipped a range and consecutive lines followed it.
func (v markerView) continuesAfterDrop(host string) bool {
	dropped, previous := false, 0
	for _, line := range v.lines {
		if line.host != host || line.stream != "stdout" {
			continue
		}
		if previous != 0 && line.seq > previous+1 {
			dropped = true
		} else if dropped && line.seq == previous+1 {
			return true
		}
		previous = line.seq
	}
	return false
}

// resolveHeldSkip plans the skip of a held operation as the owner, has another admin approve it with MFA, and applies
// it with the owner's fresh MFA bound to that approval. The plan's own author never approves it.
func (s *fullStack) resolveHeldSkip(t *testing.T, approver ownerAccount, path string, held server.Operation) server.Operation {
	t.Helper()
	reply := s.api.call(t, http.MethodPost, path+"/resolve-held/plan", s.owner.session, map[string]any{
		"baseGeneration": held.Metadata.Generation, "resolution": "skip", "reason": "the stopped node never accepted the step",
	}, idempotent())
	var plan server.ChangePlan
	decode(t, reply, http.StatusCreated, "held resolution plan", &plan)
	if plan.Status == nil || plan.Status.Phase != server.ChangePlanStatusPhaseAwaitingApproval {
		t.Fatalf("the held skip did not wait for a person's approval: %+v", plan.Status)
	}
	scope := map[string]any{"orgRef": s.org}
	if plan.Metadata.Project != nil {
		scope["projectRef"] = plan.Metadata.Project
	}
	if plan.Metadata.Environment != nil {
		scope["environmentRef"] = plan.Metadata.Environment
	}
	var page server.ApprovalPage
	decode(t, s.api.call(t, http.MethodGet, "/api/v1/organizations/"+s.org+"/approvals", approver.session, nil, nil),
		http.StatusOK, "list approvals", &page)
	var approval string
	for _, item := range page.Items {
		if item.Spec.PlanRef == plan.Metadata.Uid {
			approval = item.Metadata.Uid.String()
		}
	}
	if approval == "" {
		t.Fatalf("the held skip plan %s has no approval", plan.Metadata.Uid)
	}
	intent := maps.Clone(scope)
	intent["operation"], intent["targetRef"], intent["requestDigest"] = "approveApproval", approval, plan.Status.Digest
	headers := idempotentWith(s.proveAs(t, approver, intent))
	headers["If-Match"] = reply.etag
	decode(t, s.api.call(t, http.MethodPost, "/api/v1/organizations/"+s.org+"/approvals/"+approval+"/approve", approver.session,
		server.ApprovalDecision{}, headers), http.StatusOK, "approve the held skip", nil)
	digest, err := requestproof.ApplyDigest(plan.Status.Digest, approval)
	require(t, err)
	challenge := maps.Clone(scope)
	challenge["operation"], challenge["targetRef"], challenge["requestDigest"] = "applyChangePlan", plan.Spec.SubjectRef.Uid,
		"sha256:"+digest.String()
	headers = idempotent()
	headers["If-Match"] = reply.etag
	headers["Codename-Step-Up"] = s.provePlanApply(t, challenge)
	var operation server.Operation
	decode(t, s.api.call(t, http.MethodPost, "/api/v1/change-plans/"+plan.Metadata.Uid.String()+"/apply", s.owner.session,
		map[string]any{"approvalRef": approval}, headers), http.StatusAccepted, "apply the approved held skip", &operation)
	return operation
}

// proveAs returns a one-use step-up proof of a human other than the owner.
func (s *fullStack) proveAs(t *testing.T, human ownerAccount, intent map[string]any) string {
	t.Helper()
	var issued server.StepUpChallenge
	decode(t, s.api.call(t, http.MethodPost, "/api/v1/auth/step-up/challenge", human.session, intent, nil),
		http.StatusOK, "approval challenge", &issued)
	var proof server.StepUpProofIssued
	decode(t, s.api.call(t, http.MethodPost, "/api/v1/auth/step-up/verify", human.session, map[string]string{
		"challengeId": work.ID(issued.ChallengeId).String(), "totp": human.totp.code(t)}, nil), http.StatusOK, "approval proof", &proof)
	s.canary("approval proof", []byte(proof.Proof))
	return proof.Proof
}

// applyRelease plans the next release at the current generation and returns the apply answer.
func (r *deployTenant) applyRelease(t *testing.T, digest string) apiReply {
	t.Helper()
	plan := r.stack.plan(t, r.appPath()+"/releases/plan", map[string]any{
		"baseGeneration": r.appGeneration(t), "oci": map[string]string{"digest": digest},
	})
	return r.stack.apply(t, plan)
}

func (r *deployTenant) readOperation(t *testing.T, op server.Operation) server.Operation {
	t.Helper()
	var current server.Operation
	decode(t, r.owner.get(t, "read operation", "/api/v1/operations/"+op.Metadata.Uid.String()), http.StatusOK, "operation", &current)
	return current
}

// waitOperationStarted waits for the condition the cancellation review binds as started (an attempted step or a
// release command run) and for the signed envelope the stopped node cannot have answered.
func (r *deployTenant) waitOperationStarted(t *testing.T, op server.Operation) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		var started, signed bool
		require(t, r.stack.admin.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM codename.operation_steps
WHERE org_id=$1 AND operation_id=$2 AND attempt>0) OR EXISTS (SELECT FROM codename.release_command_runs
WHERE org_id=$1 AND operation_id=$2), EXISTS (SELECT FROM codename.signed_envelopes WHERE org_id=$1 AND operation_id=$2)`,
			r.stack.org, op.Metadata.Uid.String()).Scan(&started, &signed))
		if started && signed {
			return
		}
		if time.Now().After(deadline) {
			r.stack.logOperationProgress(t, op.Metadata.Uid)
			t.Fatalf("operation %s did not lease and sign its first step: started %t, signed %t", op.Metadata.Uid, started, signed)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// assertNoWorkRetry requires that the queue never retried the operation's dispatch with E-WORK-001.
func (r *deployTenant) assertNoWorkRetry(t *testing.T, op server.Operation) {
	t.Helper()
	var retries int
	require(t, r.stack.admin.QueryRow(t.Context(), `SELECT count(*) FROM codename_queue.river_job j,
unnest(j.errors) e WHERE j.args->>'operation_id'=$1 AND e->>'error' LIKE '%E-WORK-001%'`,
		op.Metadata.Uid.String()).Scan(&retries))
	if retries != 0 {
		t.Fatalf("operation %s retried its dispatch %d times with E-WORK-001", op.Metadata.Uid, retries)
	}
}

// waitJournalHead waits for the returned session to record the journal head it presented after the hold.
func (n *stackNode) waitJournalHead(t *testing.T, after time.Time) {
	t.Helper()
	n.session.until(t, "journal head recorded by the returned session", func() bool {
		var observed time.Time
		err := n.s.admin.QueryRow(n.s.ctx, `SELECT observed_at FROM codename.agent_progress_checkpoints
WHERE org_id=$1 AND agent_id=$2 AND enrollment_generation=1`, n.org, n.agent).Scan(&observed)
		return err == nil && observed.After(after)
	})
}

func (r *deployTenant) waitReleaseAccepted(t *testing.T, op server.Operation) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		var accepted bool
		require(t, r.stack.admin.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM codename.operations
WHERE org_id=$1 AND id=$2 AND release_id IS NOT NULL)`, r.stack.org, op.Metadata.Uid.String()).Scan(&accepted))
		if accepted {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s did not accept its release", op.Metadata.Uid)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (n *stackNode) sessionID(t *testing.T) string {
	t.Helper()
	var active string
	require(t, n.s.admin.QueryRow(n.s.ctx, `SELECT coalesce(active_session_id::text,'') FROM codename.agent_progress_checkpoints
WHERE org_id=$1 AND agent_id=$2 AND enrollment_generation=1`, n.org, n.agent).Scan(&active))
	return active
}
