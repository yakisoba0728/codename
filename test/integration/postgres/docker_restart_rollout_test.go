//go:build integration

package postgres_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/pki"
	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/bootstrap"
	"github.com/codename-dev/codename/internal/cp/worker/rollout"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/jackc/pgx/v5"
)

type restartRollout struct {
	ctx             context.Context
	admin           *pgx.Conn
	planner         *plans.Service
	session         ports.HumanSession
	human           model.TenantScope
	app             rollout.Application
	worker, signer  *postgres.Store
	placement, a, b work.ID
	release         model.OperationID
	serving         work.ID
	applied         uint64
	command         releases.Command
	key             connectorSigningKey
	signed          ports.SignedEnvelope
}

func (f *restartRollout) Submit(_ context.Context, _ rollout.Application, command releases.Command) error {
	f.command = command
	return nil
}

func newRestartRollout(t *testing.T) *restartRollout {
	t.Helper()
	ctx, admin, dsns := releasedOCIFixture(t, (work.Digest{0x74}).String())
	uid := func(tail byte) work.ID { return work.ID{6: 0x40, 8: 0x80, 15: tail} }
	ref := model.ScopeRef{InstallationID: uid(1), OrganizationID: uid(0x0a), ProjectID: uid(0xa2), EnvironmentID: uid(0xa3)}
	f := &restartRollout{admin: admin, placement: uid(0xe4), a: uid(0xe8), b: newFixtureID(t)}
	f.app.ID = uid(0xa8)
	finishFixtureRelease(t, ctx, admin, ref.OrganizationID, uid(0xf2), model.OperationCancelled)
	_, err := admin.Exec(ctx, `UPDATE codename.targets SET capabilities='{"rollout.restart":true}' WHERE (org_id,id)=($1,$2)`, ref.OrganizationID, uid(0xa5))
	require(t, err)
	_, err = admin.Exec(ctx, `WITH added AS (
    INSERT INTO codename.revisions (org_id,project_id,environment_id,application_id,id,spec_digest,immutable_spec,origin_operation_id,origin_plan_id)
    SELECT org_id,project_id,environment_id,application_id,$3,sha256('replacement'::bytea),immutable_spec,origin_operation_id,origin_plan_id
    FROM codename.revisions WHERE (org_id,id)=($1,$2) RETURNING *
)
INSERT INTO codename.revision_artifacts (org_id,project_id,environment_id,application_id,revision_id,artifact_id)
SELECT org_id,project_id,environment_id,application_id,id,$4 FROM added`, ref.OrganizationID, f.a, f.b, uid(0xe7))
	require(t, err)
	api, err := postgres.Open(ctx, dsns["api"], postgres.API, 2)
	require(t, err)
	t.Cleanup(api.Close)
	f.worker, err = postgres.OpenWorker(ctx, dsns["worker"], ref.InstallationID, 2, time.Minute)
	require(t, err)
	t.Cleanup(f.worker.Close)
	f.signer, err = postgres.Open(ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	t.Cleanup(f.signer.Close)
	f.provisionSigning(t, ctx, ports.PeerIdentity{
		InstallationID: ref.InstallationID, OrganizationID: ref.OrganizationID, AgentID: uid(0xa6), TargetID: uid(0xa5),
	})
	human, err := model.NewSubject(model.SubjectID(uid(0xa1)), model.SubjectHuman)
	require(t, err)
	f.human, err = model.NewTenantScope(human, work.ScopeEnvironment, ref)
	require(t, err)
	system, err := model.NewSubject(model.SubjectID(newFixtureID(t)), model.SubjectSystem)
	require(t, err)
	f.app.Scope, err = model.NewTenantScope(system, work.ScopeEnvironment, ref)
	require(t, err)
	var material [32]byte
	rand.Read(material[:])
	key := secretvalue.New(material[:])
	t.Cleanup(key.Destroy)
	backend, err := postgres.NewIdentityStore(api, ref.InstallationID, key)
	require(t, err)
	f.session = ports.HumanSession{ID: uid(0xdf), Subject: human.ID(), ExpiresAt: time.Now().Add(time.Hour)}
	f.ctx = backend.WithSession(ctx, f.session)
	auth, err := identity.New(backend, clock.Real{}, id.Random{}, ref.InstallationID, key)
	require(t, err)
	deployments := postgres.DeploymentStore{}
	rows := postgres.NewPlanStore(backend, deployments.Evaluate)
	store := deploy.Store{Plans: rows, Deployments: deployments, Restarts: deployments}
	registry := store.Registry(ports.PlanRegistryStub{postgres.RollbackAction: deployments.ApplyRollback})
	f.planner, err = plans.New(rows, store, registry, backend, clock.Real{}, id.Random{}, auth, auth.ConsumeConfirmationInTx, key)
	require(t, err)
	return f
}

func (f *restartRollout) accept(t *testing.T, action model.Action, revision work.ID) model.OperationID {
	t.Helper()
	var generation work.Generation
	require(t, f.admin.QueryRow(f.ctx, "SELECT generation::bigint FROM codename.applications WHERE (org_id,id)=($1,$2)",
		f.human.Ref().OrganizationID, f.app.ID).Scan(&generation))
	var input any = deploy.Request{BaseGeneration: generation, RevisionRef: &revision, PlacementRefs: []work.ID{f.placement}}
	switch action {
	case deploy.RestartAction:
		input = deploy.RestartRequest{BaseGeneration: generation, PlacementRef: &f.placement}
	case postgres.RollbackAction:
		input = map[string]any{"baseGeneration": generation, "revisionRef": revision, "placementRef": f.placement}
	}
	request := model.RequestID(newFixtureID(t))
	plan, err := f.planner.Create(f.ctx, plans.CreateRequest{
		Scope: f.human, RequestID: request, Action: action, Target: f.app.ID, IdempotencyKey: rand.Text(), Input: input,
	})
	require(t, err)
	applied, err := f.planner.Apply(f.ctx, plans.ApplyRequest{
		Scope: f.human, RequestID: request, PlanID: plan.ID, IfMatch: plans.ETag(plan.Digest), IdempotencyKey: rand.Text(), Session: f.session,
	})
	require(t, err)
	return applied.Operation.ID
}

// The product handlers approve releases, sign their Prepare input and settle
// route-free re-selections. Simulate node results and readiness observations.
func (f *restartRollout) run(t *testing.T, action model.Action, revision work.ID, ordinal uint64) {
	t.Helper()
	op := f.accept(t, action, revision)
	worker, err := bootstrap.RegisterReleaseWorker(f.worker, f)
	require(t, err)
	key := ports.StepKey{OrganizationID: f.human.Ref().OrganizationID, OperationID: op, TrustGeneration: 1, HolderID: newFixtureID(t)}
	for i, phase := range []releases.Phase{releases.Prepare, releases.Verify, releases.Shift, releases.Drain} {
		key.Step = work.StepNumber(i)
		require(t, worker.Start(f.ctx, f.app, op))
		submitted, err := worker.Advance(f.ctx, f.app, op)
		require(t, err)
		cmd := f.command
		if !submitted || cmd.Token.Phase != phase || cmd.Desired.ID != revision || cmd.Ordinal != ordinal ||
			cmd.Previous.ID != f.serving || cmd.PreviousOrdinal != f.applied {
			t.Fatalf("%s 단계 %v의 명령 불일치: %+v", action, phase, cmd)
		}
		source, err := f.worker.DockerStepSource(f.ctx, key)
		require(t, err)
		if source.Revision != revision || source.RestartOrdinal != ordinal || source.Stage != postgres.RolloutStage(i) || source.Assignment != cmd.Token.Resource.ID {
			t.Fatalf("%s 단계 %v의 명령 순번 %d, 워커 순번 %d", action, phase, ordinal, source.RestartOrdinal)
		}
		if phase == releases.Prepare && !cmd.Restart {
			f.checkPreparation(t, key, cmd)
		}
		if !cmd.Restart && cmd.Previous == cmd.Desired && (phase == releases.Shift || phase == releases.Drain) {
			if cmd.Retiring != (releases.Revision{}) {
				t.Fatal("재선택한 인스턴스가 퇴역 대상으로 지정됨")
			}
			require(t, bootstrap.SubmitDockerFixture(f.ctx, f.worker, f, f.app, cmd, key))
			continue
		}
		if phase == releases.Drain && cmd.Retiring != cmd.Previous {
			t.Fatal("기존 인스턴스가 퇴역 대상에서 누락됨")
		}
		result := releases.Result{Token: cmd.Token, Effect: releases.Succeeded, ObservedAt: time.Now().UTC()}
		if phase == releases.Shift && cmd.Previous.ID != revision && cmd.PreviousOrdinal != 0 {
			f.checkProjectionGuards(t, worker, result)
		}
		require(t, worker.Record(f.ctx, f.app, result))
		require(t, worker.Record(f.ctx, f.app, result))
	}
	if action != deploy.RestartAction {
		f.release = op
	}
	var phase string
	require(t, f.admin.QueryRow(f.ctx, `SELECT serving_revision_id::text,phase,applied_restart_ordinal::bigint
FROM codename.release_target_states WHERE (org_id,placement_id,release_id)=($1,$2,$3)`,
		key.OrganizationID, f.placement, f.release).Scan((*stringID)(&f.serving), &phase, &f.applied))
	if f.serving != revision || phase != "Ready" || f.applied != ordinal {
		t.Fatalf("%s 완료 후 대상 = %v/%s/%d, 기대 = %v/Ready/%d", action, f.serving, phase, f.applied, revision, ordinal)
	}
}

func (f *restartRollout) provisionSigning(t *testing.T, ctx context.Context, peer ports.PeerIdentity) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := f.admin.Exec(ctx, query, args...)
		require(t, err)
	}
	public, key, err := ed25519.GenerateKey(rand.Reader)
	require(t, err)
	f.key = connectorSigningKey{key}
	exec(`INSERT INTO codename.trust_keys (installation_id,key_id,purpose,trust_generation,public_key,not_before,expires_at)
VALUES ($1,'restart-test','work-signing',1,$2,now()-interval '1 minute',now()+interval '1 hour')`, peer.InstallationID, public)
	node, _, err := ed25519.GenerateKey(rand.Reader)
	require(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	root, ca, err := pki.CreateRoot(now.Add(-time.Hour), 4*time.Hour)
	require(t, err)
	authority, err := pki.New(root, ca)
	require(t, err)
	issued, _, err := authority.Issue(peer, 1, 1, [32]byte(node), now.Add(-time.Minute), now.Add(time.Hour))
	require(t, err)
	chain, err := x509.ParseCertificates(issued.ChainDER)
	require(t, err)
	exec(`UPDATE codename.agents SET public_key_fingerprint=sha256($3) WHERE (org_id,id)=($1,$2)`,
		peer.OrganizationID, peer.AgentID, node)
	exec(`INSERT INTO codename.agent_sealing_keys (org_id,agent_id,enrollment_generation,key_id,public_key)
SELECT org_id,id,enrollment_generation,sha256(delivery_public_key),delivery_public_key FROM codename.agents WHERE (org_id,id)=($1,$2)`,
		peer.OrganizationID, peer.AgentID)
	exec(`INSERT INTO codename.agent_certificates (org_id,agent_id,serial,trust_generation,enrollment_generation,
certificate_chain_der,issued_at,expires_at,activated_at) VALUES ($1,$2,$3,1,1,$4,$5,$6,now())`,
		peer.OrganizationID, peer.AgentID, chain[0].SerialNumber.Bytes(), issued.ChainDER, chain[0].NotBefore, chain[0].NotAfter)
}

func (f *restartRollout) SignApprovedStep(ctx context.Context, ref ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
	signed, err := bootstrap.SignWorkFixture(ctx, f.signer, f.app.Scope.Ref().InstallationID, "restart-test", f.key, ref)
	f.signed = signed
	return signed, err
}

func (f *restartRollout) checkPreparation(t *testing.T, key ports.StepKey, cmd releases.Command) {
	t.Helper()
	f.signed = ports.SignedEnvelope{}
	require(t, bootstrap.SubmitDockerFixture(f.ctx, f.worker, f, f.app, cmd, key))
	wire := new(agentwire.SignedEnvelope)
	require(t, agentwire.Decode(ports.WirePayload(f.signed).Bytes(), wire))
	ensure := wire.GetInput().GetEnsureRevision()
	if ensure.GetRevisionId() != cmd.Desired.ID.String() || ensure.GetRestartOrdinal() != cmd.Ordinal {
		t.Fatalf("서명된 실행 입력 = %s/%d, 명령 = %s/%d", ensure.GetRevisionId(), ensure.GetRestartOrdinal(), cmd.Desired.ID, cmd.Ordinal)
	}
}

// The new release is still serving the restarted instance at Verify. Each
// rejected write must roll back its checkpoint so the same Shift can succeed.
func (f *restartRollout) checkProjectionGuards(t *testing.T, worker rollout.Worker, shift releases.Result) {
	t.Helper()
	err := f.worker.UpdateRollout(f.ctx, f.app.Scope, f.app.ID, func(state *releases.State) error {
		progress := &state.Run.Progress[0]
		targets := state.Placements[progress.PlacementID].Targets
		target := targets[progress.Target.TargetID]
		target.AppliedOrdinal = 0
		targets[progress.Target.TargetID] = target
		progress.ObservedAt = shift.ObservedAt
		return nil
	})
	if !errors.Is(err, postgres.ErrNotFound) {
		t.Fatalf("같은 리비전의 순번 역행 결과 = %v", err)
	}
	stale := shift
	stale.ObservedAt = time.Unix(1, 0)
	if err := worker.Record(f.ctx, f.app, stale); !errors.Is(err, postgres.ErrNotFound) {
		t.Fatalf("이전 시각의 전환 결과 = %v", err)
	}
	changeGeneration := func(delta int) {
		t.Helper()
		tag, err := f.admin.Exec(f.ctx, `UPDATE codename.release_target_states
SET observed_generation=observed_generation+$3 WHERE (org_id,release_id)=($1,$2)`,
			f.human.Ref().OrganizationID, shift.Token.OperationID, delta)
		require(t, err)
		if tag.RowsAffected() != 1 {
			t.Fatal("전환 전 대상 행 누락")
		}
	}
	changeGeneration(1)
	if err := worker.Record(f.ctx, f.app, shift); !errors.Is(err, postgres.ErrNotFound) {
		t.Fatalf("이전 세대의 전환 결과 = %v", err)
	}
	changeGeneration(-1)
}

func (f *restartRollout) failRestart(t *testing.T) {
	t.Helper()
	op := f.accept(t, deploy.RestartAction, f.a)
	worker, err := bootstrap.RegisterReleaseWorker(f.worker, f)
	require(t, err)
	require(t, worker.Start(f.ctx, f.app, op))
	submitted, err := worker.Advance(f.ctx, f.app, op)
	require(t, err)
	if !submitted || f.command.Ordinal != 2 {
		t.Fatal("두 번째 재시작 명령 누락")
	}
	require(t, worker.Record(f.ctx, f.app, releases.Result{Token: f.command.Token, Effect: releases.Failed, ObservedAt: time.Now().UTC()}))
}

func TestDockerReleaseWithoutRestart(t *testing.T) {
	f := newRestartRollout(t)
	f.run(t, deploy.Action, f.a, 0)
	f.run(t, deploy.Action, f.b, 0)
}

func TestDockerRestartThenNewRevision(t *testing.T) {
	f := newRestartRollout(t)
	f.run(t, deploy.Action, f.a, 0)
	f.run(t, deploy.RestartAction, f.a, 1)
	f.run(t, deploy.Action, f.b, 0)
	f.run(t, deploy.RestartAction, f.b, 2)
	f.run(t, postgres.RollbackAction, f.a, 0)
}

func TestDockerRestartThenSameRevision(t *testing.T) {
	f := newRestartRollout(t)
	f.run(t, deploy.Action, f.a, 0)
	f.run(t, deploy.RestartAction, f.a, 1)
	f.run(t, deploy.Action, f.a, 1)
	f.failRestart(t) // Issued ordinal 2 never became the serving instance.
	f.run(t, postgres.RollbackAction, f.a, 1)
}
