//go:build integration

package postgres_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/pki"
	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/signing"
	"github.com/codename-dev/codename/internal/agent/executor"
	"github.com/codename-dev/codename/internal/agent/journal"
	"github.com/codename-dev/codename/internal/cp/bootstrap"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/workcodec"
)

const scaleKeyID = "scale-work-test"

// The worker consumes the real outbox and receipt inbox. Only the network
// transport and the external engines are replaced: the production signer,
// node binders, execution journal and receipt verification stay in the loop.
type scaleWorker struct {
	*hierarchyFixture
	signer, gateway     *postgres.Store
	key                 *signing.Ed25519
	ca                  *pki.Authority
	nodes               map[string]*scaleNode
	revision, firstHost work.ID
	rejectRemoval       work.ID
	rejectResume        bool
	lastRemoval         []byte
	delivered           chan ports.SignedEnvelope
	failed              chan error
}

type scaleNode struct {
	sequence        uint64
	target          work.TargetRef
	active, session work.ID
	journal         *journal.Journal
	key             ed25519.PrivateKey
	keyID           string
}

func (h *hierarchyFixture) startScaleWorker(t *testing.T, revision work.ID) *scaleWorker {
	t.Helper()
	return h.startRolloutWorker(t, revision, work.RuntimeDocker, work.RuntimeKubernetes)
}

func (h *hierarchyFixture) startRolloutWorker(t *testing.T, revision work.ID, kinds ...work.RuntimeKind) *scaleWorker {
	t.Helper()
	migrateFixtureQueue(t, h.ctx, h.admin, h.ref.InstallationID)
	lab := &scaleWorker{hierarchyFixture: h, revision: revision, nodes: make(map[string]*scaleNode),
		delivered: make(chan ports.SignedEnvelope, 16), failed: make(chan error, 16)}
	var err error
	lab.signer, err = postgres.Open(h.ctx, h.signerDSN, postgres.Signer, 2)
	require(t, err)
	t.Cleanup(lab.signer.Close)
	lab.gateway, err = postgres.Open(h.ctx, h.gatewayDSN, postgres.Gateway, 2)
	require(t, err)
	t.Cleanup(lab.gateway.Close)
	seed := sha256.Sum256([]byte(scaleKeyID))
	lab.key, err = signing.NewEd25519(seed[:])
	require(t, err)
	public := lab.key.PublicKey()
	_, err = h.admin.Exec(h.ctx, `INSERT INTO codename.trust_keys (installation_id,key_id,purpose,trust_generation,public_key,not_before,expires_at)
VALUES ($1,$2,'work-signing',1,$3,now()-interval '1 minute',now()+interval '1 hour')`, h.ref.InstallationID, scaleKeyID, public[:])
	require(t, err)
	root, key, err := pki.CreateRoot(time.Now().UTC().Add(-time.Hour), 4*time.Hour)
	require(t, err)
	lab.ca, err = pki.New(root, key)
	require(t, err)
	for _, kind := range kinds {
		target := work.TargetRef{Kind: kind}
		require(t, h.admin.QueryRow(h.ctx, `SELECT a.target_id::text,a.id::text FROM codename.placements p
JOIN codename.placement_group_targets t ON (t.org_id,t.group_id)=(p.org_id,p.group_id)
JOIN codename.agents a ON (a.org_id,a.target_id)=(t.org_id,t.target_id)
WHERE (p.org_id,p.application_id)=($1,$2) AND (p.id=$3)=$4`, h.orgID(), h.app, h.placement, kind == work.RuntimeDocker).Scan((*stringID)(&target.TargetID), (*stringID)(&target.AgentID)))
		lab.connect(t, target)
	}
	ctx, cancel := context.WithCancel(h.ctx)
	config := bootstrap.WorkerConfig{DatabaseDSN: h.workerDSN, Installation: h.ref.InstallationID, Principal: model.SubjectID(newFixtureID(t)), LeaseTTL: 15 * time.Second, ScanInterval: 50 * time.Millisecond}
	done := make(chan error, 1)
	go func() { done <- bootstrap.RunRolloutFixture(ctx, config, lab) }()
	t.Cleanup(func() { cancel(); require(t, <-done) })
	return lab
}

func (lab *scaleWorker) SignApprovedStep(ctx context.Context, ref ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
	signed, err := bootstrap.SignWorkFixture(ctx, lab.signer, lab.ref.InstallationID, scaleKeyID, lab.key, ref)
	if err != nil {
		select {
		case lab.failed <- err:
		case <-ctx.Done():
		}
	} else {
		select {
		case lab.delivered <- signed:
		case <-ctx.Done():
		}
	}
	return signed, err
}

func (lab *scaleWorker) connect(t *testing.T, target work.TargetRef) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require(t, err)
	now := time.Now().UTC()
	issued, _, err := lab.ca.Issue(ports.PeerIdentity{InstallationID: lab.ref.InstallationID, OrganizationID: lab.orgID(), AgentID: target.AgentID, TargetID: target.TargetID}, 1, 1, [32]byte(public), now.Add(-time.Minute), now.Add(time.Hour))
	require(t, err)
	certs, err := x509.ParseCertificates(issued.ChainDER)
	require(t, err)
	fingerprint := sha256.Sum256(public)
	j, err := journal.Open(lab.ctx, filepath.Join(t.TempDir(), "node.sqlite"), target.AgentID.String())
	require(t, err)
	t.Cleanup(func() { require(t, j.Close()) })
	node := &scaleNode{target: target, key: private, keyID: hex.EncodeToString(fingerprint[:]), journal: j, session: newFixtureID(t)}
	lab.nodes[target.AgentID.String()] = node
	_, err = lab.admin.Exec(lab.ctx, `UPDATE codename.agents SET public_key_fingerprint=$2 WHERE id=$1`, target.AgentID, fingerprint[:])
	require(t, err)
	_, err = lab.admin.Exec(lab.ctx, `INSERT INTO codename.agent_certificates (org_id,agent_id,serial,trust_generation,enrollment_generation,certificate_chain_der,issued_at,expires_at,activated_at)
VALUES ($1,$2,$3,1,1,$4,$5,$6,now())`, lab.orgID(), target.AgentID, certs[0].SerialNumber.Bytes(), issued.ChainDER, certs[0].NotBefore, certs[0].NotAfter)
	require(t, err)
	if target.Kind == work.RuntimeKubernetes {
		lab.replaceInventoryCertificate(t, target, certs[0].SerialNumber.Bytes())
	}
	_, err = lab.admin.Exec(lab.ctx, `INSERT INTO codename.agent_sealing_keys(org_id,agent_id,enrollment_generation,key_id,public_key)
SELECT org_id,id,enrollment_generation,sha256(delivery_public_key),delivery_public_key FROM codename.agents WHERE id=$1`, target.AgentID)
	require(t, err)
	_, err = lab.admin.Exec(lab.ctx, `INSERT INTO codename.agent_progress_checkpoints
(org_id,agent_id,enrollment_generation,trust_generation,journal_instance,counter,journal_digest,active_session_id,observed_at,docker_workload_capable,kubernetes_replicas_capable,docker_workload_lease_until)
VALUES ($1,$2,1,1,$3,1,sha256('scale-journal'::bytea),$4,now(),$5,$6,now()+interval '5 minutes')`, lab.orgID(), target.AgentID, newFixtureID(t), node.session, target.Kind == work.RuntimeDocker, target.Kind == work.RuntimeKubernetes)
	require(t, err)
}

// The API fixture seeds the inventory with a placeholder chain. Its SQL
// timestamp can sort after the live certificate's whole-second NotBefore.
// Retire that one placeholder and keep the synthetic inventory bound to the
// connector the worker will actually use, independent of issuance order.
func (lab *scaleWorker) replaceInventoryCertificate(t *testing.T, target work.TargetRef, serial []byte) {
	t.Helper()
	tag, err := lab.admin.Exec(lab.ctx, `WITH retired AS (
    UPDATE codename.agent_certificates SET revoked_at=now()
    WHERE org_id=$1 AND agent_id=$2 AND serial='k-cert'::bytea
      AND certificate_chain_der='k-chain'::bytea AND revoked_at IS NULL
    RETURNING org_id,agent_id,serial
)
UPDATE codename.kubernetes_node_inventory AS i SET certificate_serial=$4
FROM retired AS r
WHERE (i.org_id,i.agent_id,i.certificate_serial)=(r.org_id,r.agent_id,r.serial) AND i.target_id=$3`,
		lab.orgID(), target.AgentID, target.TargetID, serial)
	require(t, err)
	if tag.RowsAffected() != 1 {
		t.Fatal("expected to replace exactly one connector inventory certificate")
	}
}

func (lab *scaleWorker) connectorSupport(t *testing.T, enabled bool) {
	for _, node := range lab.nodes {
		if node.target.Kind == work.RuntimeKubernetes {
			_, err := lab.admin.Exec(lab.ctx, `UPDATE codename.agent_progress_checkpoints SET kubernetes_replicas_capable=$2 WHERE agent_id=$1`, node.target.AgentID, enabled)
			require(t, err)
		}
	}
}
func (lab *scaleWorker) addHost(t *testing.T) {
	t.Helper()
	target := work.TargetRef{Kind: work.RuntimeDocker, TargetID: newFixtureID(t), AgentID: newFixtureID(t)}
	_, err := lab.admin.Exec(lab.ctx, `WITH server AS (
 INSERT INTO codename.servers(org_id,id,name,roles,network_provider) VALUES ($1,$2,'scale-' || left($2::uuid::text,8),'{workload}','byo')
), target AS (
 INSERT INTO codename.targets(org_id,id,runtime,server_id) VALUES ($1,$3,'docker',$2)
), agent AS (
 INSERT INTO codename.agents(org_id,id,target_id,approved_roles,public_key_fingerprint,delivery_public_key,enrollment_generation,trust_generation,approved_at)
 VALUES ($1,$4,$3,'{workload}',sha256('scale-fingerprint'),sha256(uuid_send($4::uuid)),1,1,now())
)
INSERT INTO codename.placement_group_targets(org_id,group_id,target_id,runtime)
SELECT org_id,group_id,$3,'docker' FROM codename.placements WHERE (org_id,id)=($1,$5)`, lab.orgID(), newFixtureID(t), target.TargetID, target.AgentID, lab.placement)
	require(t, err)
	lab.connect(t, target)
}

func (lab *scaleWorker) drive(t *testing.T, operation work.ID, replicas int32, hosts int) {
	t.Helper()
	lab.driveRemoving(t, operation, replicas, hosts, 0)
}

// driveRemoving runs a scale operation whose kept Docker slots number hosts and
// whose removed slots each receive one RetireRevision step.
func (lab *scaleWorker) driveRemoving(t *testing.T, operation work.ID, replicas int32, hosts, removed int) {
	t.Helper()
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	reports := time.NewTicker(300 * time.Millisecond)
	defer reports.Stop()
	var observe func()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	run := scaleRun{worker: lab, operation: operation, replicas: replicas, hosts: hosts, removed: removed, slots: make(map[uint32]work.ID), retired: make(map[work.ID]int)}
	for {
		select {
		case <-reports.C:
			if observe != nil {
				observe()
			}
		case err := <-lab.failed:
			t.Fatalf("제품 서명 실패: %v", err)
		case signed := <-lab.delivered:
			observe = run.deliver(t, signed)
		case <-ticker.C:
			var phase string
			require(t, lab.admin.QueryRow(lab.ctx, `SELECT phase::text FROM codename.operations WHERE (org_id,id)=($1,$2)`, lab.orgID(), operation).Scan(&phase))
			if phase == "PartiallyApplied" && lab.rejectRemoval != (work.ID{}) {
				if len(run.retired) != removed || run.retired[lab.rejectRemoval] != 1 {
					t.Fatalf("잘못된 부분 감축: %v", run.retired)
				}
				return
			}
			if phase == "Failed" && lab.rejectResume && len(run.slots) == 1 && len(run.retired) == 0 {
				return
			}
			if phase != "Succeeded" {
				continue
			}
			if lab.rejectResume || lab.rejectRemoval != (work.ID{}) {
				t.Fatal("rejected runtime work was reported as a success")
			}
			run.check(t)
			return
		case <-deadline.C:
			var phase, reason, jobs, progress string
			require(t, lab.admin.QueryRow(lab.ctx, `SELECT o.phase::text,coalesce(o.reason,''),coalesce((SELECT string_agg(array_to_string(j.errors,','),';')
 FROM codename_queue.river_job j WHERE j.args->>'operation_id'=o.id::text),''),
 coalesce((SELECT string_agg(concat(s.step_no,'/',s.attempt,'/',coalesce(r.phase::text,'pending'),'/',coalesce(r.result_code,'')),',' ORDER BY s.step_no)
 FROM codename.operation_steps s LEFT JOIN codename.work_receipts r USING (org_id,operation_id,step_no,attempt)
 WHERE (s.org_id,s.operation_id)=(o.org_id,o.id)),'') FROM codename.operations o WHERE o.id=$1`, operation).Scan(&phase, &reason, &jobs, &progress))
			t.Fatalf("제품 워커 정산 지연: %s %s %s, 준비 %d, 전환 %d, 슬롯 %v, 단계/시도/영수증/코드 %s", phase, reason, jobs, run.prepared, run.shifted, run.slots, progress)
		}
	}
}

type scaleRun struct {
	worker            *scaleWorker
	operation         work.ID
	replicas          int32
	hosts, removed    int
	slots             map[uint32]work.ID
	retired           map[work.ID]int
	prepared, shifted int
}

func (run *scaleRun) deliver(t *testing.T, signed ports.SignedEnvelope) func() {
	t.Helper()
	wire := new(workcodec.SignedEnvelope)
	require(t, workcodec.Decode(ports.WirePayload(signed).Bytes(), wire))
	node := run.worker.nodes[wire.AgentId]
	if node == nil || wire.OperationId != run.operation.String() {
		t.Fatalf("승인되지 않은 대상 또는 작업: %s, %s", wire.AgentId, wire.OperationId)
	}
	return run.worker.execute(t, node, wire, func(action work.TypedAction) {
		switch a := action.(type) {
		case runtime.KubernetesRevision:
			run.connector(t, node, a.Spec())
		case runtime.DockerAction:
			p := a.Placement()
			if p.Docker.Operation == runtime.DockerRetire {
				// A removed slot is stopped, not prepared or shifted: one
				// RetireRevision on the host that still holds its container.
				if a.Kind() != work.ActionRetireRevision || p.RevisionID != run.worker.revision || run.removed == 0 {
					t.Fatalf("제거 작업 불일치: %+v", p.Docker)
				}
				run.retired[node.target.TargetID]++
				return
			}
			if p.RevisionID != run.worker.revision || p.Docker.Replicas != 1 || p.Docker.PlacementID != run.worker.placement {
				t.Fatalf("Docker 배치 불일치: %+v", p.Docker)
			}
			run.slots[p.Docker.Slot] = node.target.TargetID
		default:
			t.Fatalf("예상하지 않은 작업: %T", action)
		}
	})
}

func (run *scaleRun) connector(t *testing.T, node *scaleNode, s runtime.KubernetesRevisionSpec) {
	t.Helper()
	if s.RevisionID != run.worker.revision || s.Replicas != run.replicas {
		t.Fatalf("커넥터 리비전 또는 복제 수 불일치: %s, %d", s.RevisionID, s.Replicas)
	}
	switch s.Stage {
	case runtime.KubernetesPrepare:
		run.prepared++
	case runtime.KubernetesShift:
		if s.ExpectedActiveRevisionID != node.active {
			t.Fatal("서비스 중인 리비전과 전환 조건이 다릅니다")
		}
		node.active = s.RevisionID
		run.shifted++
	case runtime.KubernetesRestart:
		t.Fatal("복제 수 변경이 재시작으로 전달됐습니다")
	default:
		t.Fatalf("예상하지 않은 커넥터 단계: %v", s.Stage)
	}
}

func (run *scaleRun) check(t *testing.T) {
	t.Helper()
	wantTargets := run.hosts
	if run.replicas > 0 {
		wantTargets++
		if run.prepared != 1 || run.shifted != 2 {
			t.Fatalf("커넥터 작업 수 불일치: 준비 %d, 전환/확인 %d", run.prepared, run.shifted)
		}
	}
	lab, slots := run.worker, run.slots
	stop := wantTargets == 0 && run.removed > 0
	if stop {
		lab.checkStopped(t, run.operation, run.removed)
	} else {
		lab.checkSettlement(t, run.operation, wantTargets)
	}
	if len(run.retired) != run.removed {
		t.Fatalf("제거 슬롯 수 불일치: %v", run.retired)
	}
	for host, n := range run.retired {
		if n != 1 || !stop && host == lab.firstHost {
			t.Fatalf("제거 대상 호스트 불일치: %s, %d", host, n)
		}
	}
	if len(slots) != run.hosts {
		t.Fatalf("Docker 슬롯 수 불일치: %v", slots)
	}
	if run.hosts == 1 {
		lab.firstHost = slots[1]
		if lab.firstHost == (work.ID{}) {
			t.Fatal("첫 호스트의 슬롯이 없습니다")
		}
	}
	if run.hosts == 2 && (slots[1] != lab.firstHost || slots[1] == slots[2] || slots[2] == (work.ID{})) {
		t.Fatalf("호스트 할당 불일치: %v", slots)
	}
}

func (lab *scaleWorker) checkSettlement(t *testing.T, operation work.ID, want int) {
	t.Helper()
	var ready, audited bool
	var targets int
	require(t, lab.admin.QueryRow(lab.ctx, `SELECT r.phase='Ready' AND r.observed_generation=r.generation AND r.active_revision_id=$3,
    (SELECT count(*) FROM codename.release_target_states s
     WHERE (s.org_id,s.release_id)=(r.org_id,r.id) AND s.phase='Ready' AND s.serving_revision_id=$3 AND s.observed_generation=r.generation),
    (SELECT count(*) FROM codename.audit_events e WHERE (e.org_id,e.operation_id)=(o.org_id,o.id)
        AND e.action='operation.scale' AND e.result='completed')=CASE WHEN o.action='planAppScale' THEN 1 ELSE 0 END
 FROM codename.operations o JOIN codename.releases r ON (r.org_id,r.id)=(o.org_id,o.release_id)
 WHERE (o.org_id,o.id)=($1,$2)`, lab.orgID(), operation, lab.revision).Scan(&ready, &targets, &audited))
	if !ready || !audited || targets != want {
		t.Fatalf("정산 불일치: 릴리스 준비 %t, 대상 %d/%d, 감사 %t", ready, targets, want, audited)
	}
}

func (lab *scaleWorker) execute(t *testing.T, node *scaleNode, wire *workcodec.SignedEnvelope, check func(work.TypedAction)) func() {
	t.Helper()
	verify := func(_ context.Context, keyID string, input, sig []byte) error {
		if keyID != scaleKeyID || !signing.Verify(lab.key.PublicKey(), input, sig) {
			return workcodec.ErrWorkDenied
		}
		return nil
	}
	var ref runtime.ResourceRef
	var stage runtime.KubernetesRevisionStage
	var removing bool
	runner := executor.Executor{Journal: node.journal, Runtime: runtime.RuntimeExecutorStub{ApplyWork: func(ctx context.Context, v runtime.VerifiedEnvelope) (runtime.Receipt, error) {
		check(v.Action())
		if k, ok := v.Action().(runtime.KubernetesRevision); ok {
			stage = k.Spec().Stage
		}
		ref = v.Action().Resource()
		if a, ok := v.Action().(runtime.DockerAction); ok && lab.rejectResume && a.Placement().Docker.Operation == runtime.DockerEnsure {
			return runtime.Receipt{Outcome: runtime.OutcomeRejected, Resource: ref, Code: string(errcode.RUN002)}, nil
		}
		if a, ok := v.Action().(runtime.DockerAction); ok && a.Placement().Docker.Operation == runtime.DockerRetire {
			removing = true
			if node.target.TargetID == lab.rejectRemoval {
				return runtime.Receipt{Outcome: runtime.OutcomeRejected, Resource: ref, Code: string(errcode.RUN002)}, nil
			}
		}
		return runtime.Receipt{Outcome: runtime.OutcomeObserved, Resource: ref, ObservedAt: time.Now()}, nil
	}}}
	if node.target.Kind == work.RuntimeKubernetes {
		runner.Bind = executor.KubernetesRevisionBinder{Target: node.target, Installation: lab.ref.InstallationID, Namespace: "scale-workload", Verify: verify}.Bind
	} else {
		runner.Bind = executor.DockerRevisionBinder{Target: node.target, Installation: lab.ref.InstallationID, Verify: verify}.Bind
	}
	identity := &workcodec.Hello{InstallationId: lab.ref.InstallationID.String(), OrgId: lab.orgID().String(), AgentId: node.target.AgentID.String(), TargetId: node.target.TargetID.String(), TargetKind: wire.TargetKind, Roles: []workcodec.AgentRole{wire.Role}, TrustGeneration: 1, EnrollmentGeneration: 1}
	cp := &workcodec.HelloResult{ProtocolVersion: 1, PolicyGeneration: wire.PolicyGeneration}
	challenge := work.SessionChallenge(node.session)
	var counter uint64
	require(t, runner.Run(lab.ctx, wire, identity, cp, node.keyID, func(context.Context) (time.Time, error) { return time.Now().Add(15 * time.Second), nil }, func(receipt *workcodec.Receipt) error {
		report := workcodec.Clone(receipt)
		counter = report.ReportProof.JournalCounter
		report.ReportProof.SessionId = node.session.String()
		report.ReportProof.SessionChallenge = challenge[:]
		data, err := workcodec.SigningInput(report)
		require(t, err)
		report.ReportProof.Signature = ed25519.Sign(node.key, data)
		frame, err := workcodec.Canonical(report)
		require(t, err)
		if removing {
			lab.lastRemoval = frame
		}
		return lab.gateway.InsertReceipt(lab.ctx, lab.orgID(), frame)
	}))
	if node.target.Kind == work.RuntimeKubernetes {
		if stage != runtime.KubernetesPrepare {
			return nil
		}
		_, err := lab.admin.Exec(lab.ctx, `INSERT INTO codename.agent_observation_watermarks(org_id,agent_id,session_id,heartbeat_sequence,resource_id,observation_sequence,validated_at)
VALUES ($1,$2,$3,$5::bigint+1,$4,$5,now()) ON CONFLICT (org_id,agent_id,resource_id) DO UPDATE SET heartbeat_sequence=excluded.heartbeat_sequence,observation_sequence=excluded.observation_sequence`, lab.orgID(), node.target.AgentID, node.session, work.ConnectorCandidateWatermark(ref.ID, lab.revision), node.sequence+1)
		require(t, err)
	}
	_, err := lab.admin.Exec(lab.ctx, `UPDATE codename.agent_progress_checkpoints SET counter=$2,observation_heartbeat_sequence=$3,observation_lease_until=now()+interval '1 minute' WHERE agent_id=$1`, node.target.AgentID, counter, node.sequence+2)
	require(t, err)
	if removing || lab.rejectResume {
		return nil
	}
	return func() {
		node.sequence++
		seen := agentwire.RuntimeObservation(ref, runtime.Observation{Ready: true, RevisionID: lab.revision, ObservedAt: time.Now(), Conditions: []work.ResourceCondition{work.ResourceReady}}, runtime.AppliedResource{Generation: ref.Generation, RevisionID: lab.revision, OperationID: mustID(t, wire.OperationId), Step: work.StepNumber(wire.Step), WorkDigest: work.Digest(wire.WorkDigest)})
		if ensure := wire.Input.GetEnsureRevision(); ensure != nil {
			seen.Resources[0].ImageDigest = ensure.Image.Digest
		}
		if node.target.Kind == work.RuntimeDocker {
			seen.Resources[0].RestartOrdinal = new(wire.Input.GetEnsureRevision().GetRestartOrdinal())
		}
		seen.Sequence = node.sequence
		seen.ReportProof = &agentwire.ReportProof{AgentId: wire.AgentId, SessionId: node.session.String(), KeyId: node.keyID, JournalCounter: counter, ReportSequence: node.sequence, SessionChallenge: challenge[:]}
		data, err := agentwire.SigningInput(seen)
		require(t, err)
		seen.ReportProof.Signature = ed25519.Sign(node.key, data)
		frame, err := agentwire.WorkloadEvidenceFrame(seen)
		require(t, err)
		require(t, lab.gateway.InsertReceipt(lab.ctx, lab.orgID(), frame))
	}
}

// Replay the signed completion only after the final assignment is closed.
func (lab *scaleWorker) replayRemoval(t *testing.T, operation work.ID, step int32) {
	t.Helper()
	require(t, lab.gateway.InsertReceipt(lab.ctx, lab.orgID(), lab.lastRemoval))
	deadline := time.Now().Add(10 * time.Second)
	for {
		var done, valid bool
		require(t, lab.admin.QueryRow(lab.ctx, `
SELECT count(i.processed_at) = 2, count(a.request_id) = 0 AND
 (SELECT count(*) FROM codename.work_receipts WHERE (org_id,operation_id,step_no,phase)=($1,$3,$4,'Completed')) = 1
FROM codename.receipt_inbox i LEFT JOIN codename.audit_events a
 ON (a.org_id,a.request_id,a.action,a.result)=(i.org_id,i.id,'agent.receipt','denied')
WHERE i.org_id=$1 AND i.frame=$2`, lab.orgID(), lab.lastRemoval, operation, step).Scan(&done, &valid))
		if done && valid {
			return
		}
		if !valid || time.Now().After(deadline) {
			t.Fatalf("감축 영수증 재전송 실패: 처리 %t, 유효 %t", done, valid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
