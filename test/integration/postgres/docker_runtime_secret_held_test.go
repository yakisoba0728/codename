//go:build integration

package postgres_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/jackc/pgx/v5"
)

type heldDeliveryFixture struct {
	ctx      context.Context
	admin    *pgx.Conn
	worker   *postgres.Store
	signer   *postgres.Store
	install  work.ID
	scope    model.TenantScope
	ensure   ports.StepKey
	delivery ports.StepKey
	input    func(postgres.DockerStep) ([]byte, work.Digest, error)
	binding  postgres.DockerSecretBinding
	seal     work.Digest
	version  work.ID
	api      string
	// purpose is the delivery purpose the retry review binds: runtime or registry-pull.
	purpose string
}

// newHeldDeliveryFixture signs one runtime delivery and holds it: its envelope
// expired without an acknowledgement.
func newHeldDeliveryFixture(t *testing.T, digest string) *heldDeliveryFixture {
	t.Helper()
	ctx, admin, dsns := releasedOCIFixture(t, digest)
	installation := work.ID{6: 0x40, 8: 0x80, 15: 1}
	org := work.ID{6: 0x40, 8: 0x80, 15: 0x0a}
	ensure := ports.StepKey{OrganizationID: org, OperationID: ports.OperationID(work.ID{6: 0x40, 8: 0x80, 15: 0xf2}),
		TrustGeneration: 1, HolderID: newFixtureID(t)}
	worker, err := postgres.OpenWorker(ctx, dsns["worker"], installation, 2, time.Minute)
	require(t, err)
	t.Cleanup(worker.Close)
	signer, err := postgres.Open(ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	t.Cleanup(signer.Close)
	source, err := worker.DockerStepSource(ctx, ensure)
	require(t, err)
	f := &heldDeliveryFixture{api: dsns["api"], ctx: ctx, admin: admin, worker: worker, signer: signer, install: installation, ensure: ensure,
		purpose: work.RuntimeSecretPurpose,
		binding: postgres.DockerSecretBinding{Secret: newFixtureID(t), Ref: work.RuntimeSecret{Key: "APP_TOKEN", Version: newFixtureID(t)}}}
	public := sha256.Sum256([]byte("runtime delivery public key fixture"))
	f.seal = sha256.Sum256(public[:])
	payload := sha256.Sum256([]byte("runtime storage ciphertext fixture"))
	f.version = newFixtureID(t)
	seedDockerRuntimeSecret(t, ctx, admin, org, source, f.binding, f.version, f.seal, public, payload)
	f.delivery = ensure
	f.delivery.Step, _ = work.DockerSecretStep(ensure.Step, 0)
	return f.hold(t)
}

// newHeldPullFixture signs one registry-pull delivery of a private image and
// holds it, the way newHeldDeliveryFixture holds a runtime delivery.
func newHeldPullFixture(t *testing.T, digest string) *heldDeliveryFixture {
	t.Helper()
	ctx, admin, dsns := releasedOCIFixture(t, digest)
	installation := work.ID{6: 0x40, 8: 0x80, 15: 1}
	org := work.ID{6: 0x40, 8: 0x80, 15: 0x0a}
	operation := work.ID{6: 0x40, 8: 0x80, 15: 0xf2}
	registry := work.ID{6: 0x40, 8: 0x80, 15: 0xe1}
	worker, err := postgres.OpenWorker(ctx, dsns["worker"], installation, 2, time.Minute)
	require(t, err)
	t.Cleanup(worker.Close)
	signer, err := postgres.Open(ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	t.Cleanup(signer.Close)
	secret, version := newFixtureID(t), newFixtureID(t)
	public := sha256.Sum256([]byte("registry pull delivery public key fixture"))
	seal := sha256.Sum256(public[:])
	payload := sha256.Sum256([]byte("registry pull storage ciphertext fixture"))
	var project, environment, agent work.ID
	require(t, admin.QueryRow(ctx, `SELECT o.project_id,o.environment_id,(SELECT id FROM codename.agents WHERE org_id=o.org_id LIMIT 1)
FROM codename.operations o WHERE (o.org_id,o.id)=($1,$2)`, org, operation).Scan(&project, &environment, &agent))
	_, err = admin.Exec(ctx, `INSERT INTO codename.secret_refs(org_id,project_id,environment_id,id,secret_key,delivery_mode,platform_generated)
VALUES ($1,$2,$3,$4,'REGISTRY_PULL','file',true)`, org, project, environment, secret)
	require(t, err)
	_, err = admin.Exec(ctx, `INSERT INTO codename.secret_versions(org_id,secret_id,id,version_no,purpose) VALUES ($1,$2,$3,1,'registry-pull')`,
		org, secret, version)
	require(t, err)
	_, err = admin.Exec(ctx, `INSERT INTO codename.secret_payloads(org_id,version_id,key_id,ciphertext,purpose)
VALUES ($1,$2,'fixture-storage',$3,'registry-pull')`, org, version, payload[:])
	require(t, err)
	_, err = admin.Exec(ctx, `UPDATE codename.registry_accounts SET pull_version_id=$3 WHERE (org_id,id)=($1,$2)`, org, registry, version)
	require(t, err)
	_, err = admin.Exec(ctx, `INSERT INTO codename.approved_registry_pulls(org_id,operation_id,registry_id,registry_generation,version_id)
SELECT org_id,$2,id,generation,pull_version_id FROM codename.registry_accounts WHERE (org_id,id)=($1,$3)`, org, operation, registry)
	require(t, err)
	_, err = admin.Exec(ctx, `INSERT INTO codename.agent_sealing_keys(org_id,agent_id,enrollment_generation,key_id,public_key)
VALUES ($1,$2,1,$3,$4)`, org, agent, seal[:], public[:])
	require(t, err)
	deliveryStep, ensureStep := work.DockerPullSteps(0, false)
	ensure := ports.StepKey{OrganizationID: org, OperationID: ports.OperationID(operation), Step: ensureStep,
		TrustGeneration: 1, HolderID: newFixtureID(t)}
	f := &heldDeliveryFixture{api: dsns["api"], ctx: ctx, admin: admin, worker: worker, signer: signer, install: installation, ensure: ensure,
		purpose: "registry-pull", seal: seal,
		binding: postgres.DockerSecretBinding{Secret: secret, Ref: work.RuntimeSecret{Key: "REGISTRY_PULL", Version: version}}}
	f.delivery = ensure
	f.delivery.Step = deliveryStep
	return f.hold(t)
}

// The product work digest excludes the sealed bytes and key ID. A rotation
// must be caught by the retry binding, not a hash over the sealed input.
func (f *heldDeliveryFixture) deliveryInput(step work.StepNumber) func(postgres.DockerStep) ([]byte, work.Digest, error) {
	return func(source postgres.DockerStep) ([]byte, work.Digest, error) {
		raw, err := f.encodeDelivery(step, source)
		if err != nil {
			return nil, work.Digest{}, err
		}
		input, err := agentwire.DecodeSignerInput(raw)
		if err != nil {
			return nil, work.Digest{}, err
		}
		envelope, err := agentwire.PrepareSignerEnvelope(agentwire.SignerEnvelope{
			WorkAuthorization: agentwire.WorkAuthorization{WorkAttempt: agentwire.WorkAttempt{
				OperationID: work.ID(f.delivery.OperationID), AgentID: source.Agent, TargetID: source.Target,
				Step: step, ResourceGeneration: work.Generation(source.Generation),
			}, InputDigest: input.Digest},
			InstallationID: f.install, OrganizationID: f.delivery.OrganizationID, ProjectID: source.Project, EnvironmentID: source.Environment,
			ResourceID: source.Resource, Role: work.RoleWorkload, Scope: work.ScopeEnvironment, Input: input,
		})
		return raw, envelope.WorkDigest, err
	}
}

func (f *heldDeliveryFixture) encodeDelivery(step work.StepNumber, source postgres.DockerStep) ([]byte, error) {
	input := agentwire.BuildDeliveryInput{
		Secret: f.binding.Secret, Version: f.binding.Ref.Version, KeyID: source.PullKey, Sealed: []byte("sealed for a held delivery"),
	}
	if f.purpose == work.RuntimeSecretPurpose {
		return agentwire.EncodeDockerSecretDelivery(source.Target, f.binding.Ref, input)
	}
	image, err := agentwire.PullImageDigest(source.Repository, source.ImageDigest, source.PullVersion)
	if err != nil {
		return nil, err
	}
	logical, _, _ := work.DockerPullStep(step)
	_, ensure := work.DockerPullSteps(logical, work.DockerPullRetry(step))
	return agentwire.EncodeImagePullDelivery(ensure, image, input)
}

// hold signs the delivery in f.delivery and holds it: its envelope expired
// without an acknowledgement.
func (f *heldDeliveryFixture) hold(t *testing.T) *heldDeliveryFixture {
	t.Helper()
	f.input = f.deliveryInput(f.delivery.Step)
	org := f.ensure.OrganizationID
	_, err := f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	require(t, err)
	require(t, f.signer.InSigningStep(f.ctx, f.install, f.delivery, func(tx *postgres.SigningStepTx) error {
		return tx.StoreSignature(f.ctx, 1, "fixture", make([]byte, 64))
	}))
	_, err = f.admin.Exec(f.ctx, `UPDATE codename.step_signing_intents
SET issued_at=statement_timestamp()-interval '200 seconds',expires_at=statement_timestamp()-interval '150 seconds'
WHERE (org_id,operation_id,step_no)=($1,$2,$3)`, org, f.delivery.OperationID, f.delivery.Step)
	require(t, err)
	_, err = f.admin.Exec(f.ctx, `UPDATE codename.signed_envelopes SET signed_at=statement_timestamp()-interval '190 seconds'
WHERE (org_id,operation_id,step_no)=($1,$2,$3)`, org, f.delivery.OperationID, f.delivery.Step)
	require(t, err)
	require(t, f.worker.HoldUnacknowledged(f.ctx, org))
	if phase := operationPhase(t, f.ctx, f.admin, f.delivery); phase != "Held" {
		t.Fatalf("만료된 전달이 보류되지 않았습니다: %s", phase)
	}
	principal, err := model.NewSubject(model.SubjectID(f.install), model.SubjectSystem)
	require(t, err)
	f.scope, err = model.NewTenantScope(principal, work.ScopeOrganization, model.ScopeRef{InstallationID: f.install, OrganizationID: org})
	require(t, err)
	return f
}

// receipt records an Accepted receipt whose report names the given session.
func (f *heldDeliveryFixture) receipt(t *testing.T, session string) {
	t.Helper()
	_, err := f.admin.Exec(f.ctx, `DELETE FROM codename.work_receipts WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step)
	require(t, err)
	f.recordReceipt(t, session, "Accepted", 1)
}

func (f *heldDeliveryFixture) recordReceipt(t *testing.T, session, phase string, counter int) {
	t.Helper()
	_, err := f.admin.Exec(f.ctx, `INSERT INTO codename.work_receipts
    (org_id,operation_id,step_no,work_digest,sequence_no,attempt,agent_id,target_id,phase,observed_generation,report_counter,
    report_content_digest,report_digest,report_signing_bytes,report_key_id,report_signature)
SELECT org_id,operation_id,step_no,work_digest,sequence_no,attempt,agent_id,target_id,$5,0,$6,
    sha256(convert_to($4,'UTF8')),sha256(convert_to($4,'UTF8')),convert_to($4,'UTF8'),'fixture',decode(repeat('00',64),'hex')
FROM codename.step_signing_intents WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step, phase+" session "+session, phase, counter)
	require(t, err)
}

func (f *heldDeliveryFixture) currentSession(t *testing.T) string {
	t.Helper()
	var session string
	require(t, f.admin.QueryRow(f.ctx, `SELECT c.active_session_id::text FROM codename.agent_progress_checkpoints c
JOIN codename.step_signing_intents i ON (c.org_id,c.agent_id)=(i.org_id,i.agent_id)
WHERE (i.org_id,i.operation_id,i.step_no)=($1,$2,$3)`, f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step).Scan(&session))
	return session
}

// N3 R-1: a held delivery whose only receipt belongs to an ended session had no
// lasting effect. It leaves the hold without a human resolution. A receipt of
// the current session proves nothing, since a replay re-signs older
// acceptances, so that delivery stays held for a human retry.
func TestDockerRuntimeSecretEndedSessionReceiptLeavesHold(t *testing.T) {
	const digest = "6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f"
	f := newHeldDeliveryFixture(t, digest)
	current := f.currentSession(t)

	f.receipt(t, current)
	require(t, f.worker.ReconcileHeldReceipts(f.ctx, f.scope))
	if phase := operationPhase(t, f.ctx, f.admin, f.delivery); phase != "Held" {
		t.Fatalf("현재 세션의 영수증으로 보류를 해소했습니다: %s", phase)
	}

	f.receipt(t, "00000000-0000-4000-8000-0000000000e1")
	require(t, f.worker.ReconcileHeldReceipts(f.ctx, f.scope))
	if phase := operationPhase(t, f.ctx, f.admin, f.delivery); phase == "Held" {
		t.Fatal("끝난 세션의 영수증만 있는데도 보류가 남았습니다")
	}
	next := f.delivery
	next.Step, _ = work.NextDockerSecretStep(f.delivery.Step)
	fence, err := f.worker.PrepareDockerStep(f.ctx, next, f.deliveryInput(next.Step))
	require(t, err)
	if fence.Attempt != 1 {
		t.Fatalf("다음 라운드가 새 단계 키의 첫 시도가 아닙니다: %+v", fence)
	}
}

// N3 R-2: a human retry release of a delivery taken in the current session
// issues a new attempt on the same step key. The reviewed binding carries the
// secret, version, purpose and sealing key, and the resource fence is kept.
func TestDockerRuntimeSecretHeldRetryReissuesTheSameStepKey(t *testing.T) {
	const digest = "7070707070707070707070707070707070707070707070707070707070707070"
	f := newHeldDeliveryFixture(t, digest)
	f.receipt(t, f.currentSession(t))

	stages, _, err := f.worker.DockerSecretStages(f.ctx, f.ensure, 1)
	require(t, err)
	if stages[0].Phase != "pending" || stages[0].RetryApproved {
		t.Fatalf("해제 전에 재시도가 승인된 것으로 읽혔습니다: %+v", stages[0])
	}
	f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
	stages, _, err = f.worker.DockerSecretStages(f.ctx, f.ensure, 1)
	require(t, err)
	if stages[0].Step != f.delivery.Step || !stages[0].RetryApproved {
		t.Fatalf("적용된 해제를 읽지 못했습니다: %+v", stages[0])
	}
	second, err := f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	require(t, err)
	if second.Attempt != 2 {
		t.Fatalf("같은 단계 키의 다음 시도가 아닙니다: %+v", second)
	}
	var same bool
	require(t, f.admin.QueryRow(f.ctx, `SELECT count(*)=2 AND count(DISTINCT resource_fence)=1 AND count(DISTINCT delivery_key_id)=1
    AND count(DISTINCT delivery_secret_version_id)=1 AND bool_and(delivery_purpose='runtime') AND bool_and(authorized_action='DeliverSecret')
FROM codename.step_signing_intents WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step).Scan(&same))
	if !same {
		t.Fatal("재시도 의도가 원래 전달의 펜스·봉인 키·시크릿 버전·용도를 보존하지 않았습니다")
	}
	require(t, f.signer.InSigningStep(f.ctx, f.install, f.delivery, func(tx *postgres.SigningStepTx) error {
		return tx.StoreSignature(f.ctx, 2, "fixture", make([]byte, 64))
	}))
	stages, _, err = f.worker.DockerSecretStages(f.ctx, f.ensure, 1)
	require(t, err)
	if stages[0].Attempt != 2 || stages[0].RetryApproved {
		t.Fatalf("한 번의 해제가 두 번째 시도에도 이어졌습니다: %+v", stages[0])
	}
}

// A release reviewed for another sealing key or secret version cannot carry
// the delivery: the retry fails with the plan-changed code.
func TestDockerRuntimeSecretHeldRetryBindingMismatchIsRejected(t *testing.T) {
	const digest = "7171717171717171717171717171717171717171717171717171717171717171"
	f := newHeldDeliveryFixture(t, digest)
	f.receipt(t, f.currentSession(t))
	rotated := f.seal
	rotated[0] ^= 1
	f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, rotated)
	_, err := f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	expectCode(t, err, errcode.PLAN003)
}

// applyRetry records an applied human retry review for the held delivery, the
// way the resolve-held plan leaves it.
func (f *heldDeliveryFixture) applyRetry(t *testing.T, secret, version work.ID, seal work.Digest) {
	t.Helper()
	var agent, target work.ID
	var digest []byte
	var enrollment, trust int64
	require(t, f.admin.QueryRow(f.ctx, `SELECT agent_id,target_id,work_digest::bytea,enrollment_generation::bigint,trust_generation::bigint
FROM codename.step_signing_intents WHERE (org_id,operation_id,step_no,attempt)=($1,$2,$3,1)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step).Scan(&agent, &target, &digest, &enrollment, &trust))
	type delivery struct {
		Secret, Version work.ID
		Purpose         string
		SealKey         work.Digest
	}
	type binding struct {
		Attempt           int32
		WorkDigest        work.Digest
		Agent, Target     work.ID
		Trust, Enrollment int64
		Action            work.ActionKind
		Delivery          delivery
	}
	type hold struct {
		Parent model.OperationID
		Step   work.StepNumber
		Reason model.OperationReason
		Retry  binding
	}
	reviewed, err := json.Marshal([]hold{{Parent: f.delivery.OperationID, Step: f.delivery.Step, Reason: model.ReasonResultUnknown,
		Retry: binding{Attempt: 1, WorkDigest: work.Digest(digest), Agent: agent, Target: target, Trust: trust, Enrollment: enrollment,
			Action: work.ActionDeliverSecret, Delivery: delivery{Secret: secret, Version: version, Purpose: f.purpose, SealKey: seal}}}})
	require(t, err)
	_, err = f.admin.Exec(f.ctx, `WITH reviewed AS (
  INSERT INTO codename.change_plans (org_id,id,project_id,environment_id,actor_id,actor_kind,action,subject_kind,subject_id,
    input_digest,diff_digest,plan_digest,typed_input,sanitized_diff,base_generation,base_policy_generation,trust_generation,
    risk_level,impact,change_count,phase,expires_at)
  SELECT org_id,gen_random_uuid(),project_id,environment_id,actor_id,'human','planResolveHeldOperation','Operation',id,
    sha256('input'),sha256('diff'),sha256('plan'),'{"resolution":"retry"}',$3::jsonb,1,1,1,'sensitive','instant',1,'Applied',now()+interval '1 minute'
  FROM codename.operations WHERE (org_id,id)=($1,$2) RETURNING *
), resolution AS (
  INSERT INTO codename.operations (org_id,id,project_id,environment_id,plan_id,plan_digest,actor_id,subject_kind,subject_id,
    action,scope_kind,authority,authority_ref,trust_generation,policy_generation,phase,finished_at)
  SELECT org_id,gen_random_uuid(),project_id,environment_id,id,plan_digest,actor_id,subject_kind,subject_id,action,
    'environment','managed',actor_id,1,1,'Succeeded',now() FROM reviewed
  RETURNING org_id,id,project_id,environment_id
)
INSERT INTO codename.domain_events (org_id,id,project_id,environment_id,event_type,source,occurred_at,payload)
SELECT org_id,gen_random_uuid(),project_id,environment_id,'example.codename.deployment.retry','operations/'||$2::text,now(),
  jsonb_build_object('OperationRef',id) FROM resolution`, f.delivery.OrganizationID, f.delivery.OperationID, string(reviewed))
	require(t, err)
	// Applying the release resumes the held parent; the envelope's lease has long expired.
	_, err = f.admin.Exec(f.ctx, `UPDATE codename.operations SET phase='Queued',reason=NULL WHERE (org_id,id)=($1,$2)`,
		f.delivery.OrganizationID, f.delivery.OperationID)
	require(t, err)
	_, err = f.admin.Exec(f.ctx, `UPDATE codename.operation_steps SET lease_holder=NULL,lease_expires_at=NULL WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step)
	require(t, err)
}

// reviewRetry runs the resolve-held review for the held delivery as the API
// would when it plans or applies a retry.
func (f *heldDeliveryFixture) reviewRetry(t *testing.T, resolution deploy.Resolution) error {
	t.Helper()
	api, err := postgres.Open(f.ctx, f.api, postgres.API, 2)
	require(t, err)
	defer api.Close()
	// The shared fixture names its subject kind in lower case, which the scoped
	// held-deployment lookup does not match.
	_, err = f.admin.Exec(f.ctx, `UPDATE codename.operations SET subject_kind='Application' WHERE (org_id,id)=($1,$2)`,
		f.delivery.OrganizationID, f.delivery.OperationID)
	require(t, err)
	var installation, project, environment work.ID
	require(t, f.admin.QueryRow(f.ctx, `SELECT o.installation_id,op.project_id,op.environment_id FROM codename.operations op
JOIN codename.organizations o ON o.id=op.org_id WHERE (op.org_id,op.id)=($1,$2)`,
		f.delivery.OrganizationID, f.delivery.OperationID).Scan(&installation, &project, &environment))
	ref := model.ScopeRef{InstallationID: installation, OrganizationID: f.delivery.OrganizationID,
		ProjectID: project, EnvironmentID: environment}
	subject, err := model.NewSubject(model.SubjectID(newFixtureID(t)), model.SubjectHuman)
	require(t, err)
	scope, err := model.NewTenantScope(subject, work.ScopeEnvironment, ref)
	require(t, err)
	holds := postgres.DeploymentHolds{CheckRetryAgent: func(context.Context, ports.HeldRetryAgentRequest) (bool, error) { return true, nil }}
	return api.InTenantTx(f.ctx, scope, ports.ReadOnly, func(ctx context.Context, tx ports.TenantTx) error {
		_, err := holds.ResolveHeld(ctx, tx, ports.ScopedResource{Scope: ref, Resource: work.ResourceRef{ID: work.ID(f.delivery.OperationID)}},
			deploy.ResolveRequest{Resolution: resolution, Reason: "reviewed delivery"})
		return err
	})
}

// N3 R-2/R-8: the resolve-held review offers a retry only for a delivery whose
// result is unknown in the node's current session, and keeps the secret
// version and sealing key checks. Deliveries confirmed without effect are
// skipped or rolled back, never retried.
func TestDockerRuntimeSecretHeldRetryReview(t *testing.T) {
	const digest = "7272727272727272727272727272727272727272727272727272727272727272"
	newHeldDeliveryFixture(t, digest).checkRetryReview(t)
}

func TestDockerRegistryPullHeldRetryReview(t *testing.T) {
	const digest = "7777777777777777777777777777777777777777777777777777777777777777"
	newHeldPullFixture(t, digest).checkRetryReview(t)
}

func (f *heldDeliveryFixture) checkRetryReview(t *testing.T) {
	t.Helper()
	expectCode(t, f.reviewRetry(t, deploy.Retry), errcode.REQ006) // no receipt: nothing shows the delivery was taken
	f.receipt(t, "00000000-0000-4000-8000-0000000000e1")
	expectCode(t, f.reviewRetry(t, deploy.Retry), errcode.REQ006) // ended session: the next round continues instead
	f.receipt(t, f.currentSession(t))
	if err := f.reviewRetry(t, deploy.Retry); err != nil {
		p, _ := errcode.ToProblem(err, "00000000-0000-4000-8000-000000000001")
		t.Fatalf("%s", p.Detail)
	}
	f.recordReceipt(t, f.currentSession(t), "ResultUnknown", 2)
	require(t, f.reviewRetry(t, deploy.Retry))
	require(t, f.worker.ReconcileHeldReceipts(f.ctx, f.scope))
	if operationPhase(t, f.ctx, f.admin, f.delivery) != "Held" || f.intents(t) != 1 {
		t.Fatal("current-session ResultUnknown advanced without an applied human release")
	}
	_, err := f.admin.Exec(f.ctx, `UPDATE codename.secret_versions SET revoked_at=now() WHERE id=$1`, f.binding.Ref.Version)
	require(t, err)
	expectCode(t, f.reviewRetry(t, deploy.Retry), errcode.REQ006) // revoked secret version
}

// agent returns the node that holds the delivery.
func (f *heldDeliveryFixture) agent(t *testing.T) work.ID {
	t.Helper()
	var agent work.ID
	require(t, f.admin.QueryRow(f.ctx, `SELECT agent_id FROM codename.step_signing_intents WHERE (org_id,operation_id,step_no,attempt)=($1,$2,$3,1)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step).Scan(&agent))
	return agent
}

// rotateSealKey retires the node's sealing key. With replace set, a new key
// takes its place, the way a node replacement binds one.
func (f *heldDeliveryFixture) rotateSealKey(t *testing.T, replace bool) work.Digest {
	t.Helper()
	agent := f.agent(t)
	_, err := f.admin.Exec(f.ctx, `UPDATE codename.agent_sealing_keys SET retired_at=clock_timestamp() WHERE (org_id,agent_id,key_id)=($1,$2,$3)`,
		f.delivery.OrganizationID, agent, f.seal[:])
	require(t, err)
	if !replace {
		return work.Digest{}
	}
	public := sha256.Sum256([]byte("rotated runtime delivery public key fixture"))
	next := sha256.Sum256(public[:])
	_, err = f.admin.Exec(f.ctx, `INSERT INTO codename.agent_sealing_keys(org_id,agent_id,enrollment_generation,key_id,public_key)
VALUES ($1,$2,1,$3,$4)`, f.delivery.OrganizationID, agent, next[:], public[:])
	require(t, err)
	return next
}

func (f *heldDeliveryFixture) intents(t *testing.T) int {
	t.Helper()
	var count int
	require(t, f.admin.QueryRow(f.ctx, `SELECT count(*) FROM codename.step_signing_intents WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step).Scan(&count))
	return count
}

// N3 R-8: a retry reviewed against one sealing key cannot carry the delivery
// once the node's key has been rotated. The recheck refuses it with the
// plan-changed code and signs no second attempt, so the review is planned
// again against the current key.
func TestDockerRuntimeSecretHeldRetryRefusedAfterSealKeyRotation(t *testing.T) {
	const digest = "7373737373737373737373737373737373737373737373737373737373737373"
	f := newHeldDeliveryFixture(t, digest)
	f.receipt(t, f.currentSession(t))
	f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
	next := f.rotateSealKey(t, true)
	source, err := f.worker.DockerStepSource(f.ctx, f.ensure)
	require(t, err)
	if source.PullKey != next {
		t.Fatalf("노드의 현재 봉인 키가 교체된 키가 아닙니다: %x", source.PullKey)
	}
	_, err = f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	expectCode(t, err, errcode.PLAN003)
	if count := f.intents(t); count != 1 {
		t.Fatalf("교체된 키로 두 번째 시도를 서명 의도로 남겼습니다: %d", count)
	}
}

// N3 R-3/R-8: when the sealing key is rotated away and no key replaces it, the
// recheck of the delivery fails with the secret code. The worker settles that
// code by the stage it reads: a released retry returns to the hold and a
// rejected delivery fails the release (TestFailedDeliveryRecheckSettlement).
// Here the store side: neither stage gets a new attempt.
func TestDockerRuntimeSecretRecheckFailsAfterSealKeyRetired(t *testing.T) {
	const digest = "7474747474747474747474747474747474747474747474747474747474747474"
	f := newHeldDeliveryFixture(t, digest)
	f.receipt(t, f.currentSession(t))
	f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
	f.rotateSealKey(t, false)
	stages, _, err := f.worker.DockerSecretStages(f.ctx, f.ensure, 1)
	require(t, err)
	if !stages[0].RetryApproved || stages[0].Phase != "pending" {
		t.Fatalf("해제된 재시도가 보류 상태로 읽히지 않았습니다: %+v", stages[0])
	}
	_, err = f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	expectCode(t, err, errcode.SECRET001)
	if count := f.intents(t); count != 1 {
		t.Fatalf("봉인 키가 없는데 두 번째 시도를 남겼습니다: %d", count)
	}
}

// N3 R-2/R-8 for a registry pull: a human retry release of a held pull
// delivery takes the same step key again with the reviewed secret version and
// sealing key. Once the node's sealing key is rotated, the retry is refused
// with the plan-changed code and no second attempt is signed.
func TestDockerRegistryPullHeldRetry(t *testing.T) {
	const digest = "7575757575757575757575757575757575757575757575757575757575757575"
	f := newHeldPullFixture(t, digest)
	f.receipt(t, f.currentSession(t))
	_, ensure := work.DockerPullSteps(0, false)
	staged, _, err := f.worker.ImagePullStages(f.ctx, f.ensure, f.delivery.Step, ensure)
	require(t, err)
	if staged.Phase != "pending" || staged.RetryApproved {
		t.Fatalf("해제 전에 풀 전달의 재시도가 승인된 것으로 읽혔습니다: %+v", staged)
	}
	f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
	staged, _, err = f.worker.ImagePullStages(f.ctx, f.ensure, f.delivery.Step, ensure)
	require(t, err)
	if !staged.RetryApproved || staged.Attempt != 1 {
		t.Fatalf("적용된 해제를 읽지 못했습니다: %+v", staged)
	}
	next := f.rotateSealKey(t, true)
	_, err = f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	expectCode(t, err, errcode.PLAN003)
	if count := f.intents(t); count != 1 {
		t.Fatalf("교체된 키 %x로 두 번째 시도를 남겼습니다: %d", next[:4], count)
	}
}

// The same release carries the pull delivery while the reviewed sealing key is
// still the node's current one: attempt 2 on the same step key, the pull
// secret version and the key unchanged.
func TestDockerRegistryPullHeldRetryReissuesTheSameStepKey(t *testing.T) {
	const digest = "7676767676767676767676767676767676767676767676767676767676767676"
	f := newHeldPullFixture(t, digest)
	f.receipt(t, f.currentSession(t))
	f.recordReceipt(t, f.currentSession(t), "ResultUnknown", 2)
	require(t, f.reviewRetry(t, deploy.Retry))
	f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
	second, err := f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
	require(t, err)
	if second.Attempt != 2 {
		t.Fatalf("같은 단계 키의 다음 시도가 아닙니다: %+v", second)
	}
	var same bool
	require(t, f.admin.QueryRow(f.ctx, `SELECT count(*)=2 AND count(DISTINCT resource_fence)=1 AND count(DISTINCT delivery_key_id)=1
    AND count(DISTINCT delivery_secret_version_id)=1 AND count(DISTINCT work_digest)=1
    AND bool_and(delivery_purpose='registry-pull') AND bool_and(authorized_action='DeliverSecret')
FROM codename.step_signing_intents WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
		f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step).Scan(&same))
	if !same {
		t.Fatal("풀 전달의 재시도 의도가 펜스·봉인 키·시크릿 버전·용도를 보존하지 않았습니다")
	}
	require(t, f.signer.InSigningStep(f.ctx, f.install, f.delivery, func(tx *postgres.SigningStepTx) error {
		return tx.StoreSignature(f.ctx, 2, "fixture", make([]byte, 64))
	}))
	stage, _, err := f.worker.ImagePullStages(f.ctx, f.ensure, f.delivery.Step, f.ensure.Step)
	require(t, err)
	if stage.Attempt != 2 || stage.RetryApproved || stage.Phase != "pending" || len(stage.Accepted.SigningBytes) != 0 {
		t.Fatal("a release or receipt was carried over to the next pull attempt")
	}
}
