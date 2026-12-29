//go:build integration

package postgres_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestPreviewRuntimeKeys(t *testing.T) {
	b, dsns := newImageBinding(t)
	const name = "PR_API_KEY"
	f := b.setupLivePreview(t, name)
	variables, _ := b.listed(t, b.orgPath+"/projects/"+b.project.String()+"/environments", "preview-vars")
	f.seedSecret(t, b.project.String(), "", name, 1)
	f.seedSecret(t, b.project.String(), b.environment.String(), name, 1)
	f.seedSecret(t, b.project.String(), variables.String(), "UNSELECTED", 1)
	head := ports.PullRequestObservation{Number: 71, Open: true, BaseRepositoryID: 34, HeadRepositoryID: 34, BaseBranch: "stable", Head: strings.Repeat("b", 40)}
	dispatch := func() {
		t.Helper()
		if !f.observe(t, head).Admitted {
			t.Fatal("preview not admitted")
		}
		require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	}
	dispatch()
	row := b.previewCandidate(t)
	if row.ApplicationRef != nil || row.Failure == nil || *row.Failure != "configuration" {
		t.Fatal("a missing preview key must not fall back to the project or template environment")
	}
	versions := f.seedSecret(t, b.project.String(), variables.String(), name, 2)
	head.Head = strings.Repeat("c", 40)
	dispatch()
	row = b.previewCandidate(t)
	if row.ApplicationRef == nil || row.EnvironmentRef == nil || row.OperationRef == nil {
		t.Fatal("a dedicated key did not admit the preview")
	}
	operation, app := work.ID(*row.OperationRef), work.ID(*row.ApplicationRef)
	revision := b.finalizePreview(t, f, operation, app)
	ref := model.ScopeRef{InstallationID: b.installation, OrganizationID: b.org, ProjectID: b.project, EnvironmentID: work.ID(*row.EnvironmentRef)}
	scope, err := model.NewTenantScope(f.actor, work.ScopeEnvironment, ref)
	require(t, err)
	worker, err := postgres.OpenWorker(b.ctx, dsns["worker"], b.installation, 2, time.Minute)
	require(t, err)
	defer worker.Close()
	signer, err := postgres.Open(b.ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	defer signer.Close()
	// The synthetic workload host is connected and eligible for reservation.
	b.exec(t, `INSERT INTO codename.agent_progress_checkpoints
 (org_id,agent_id,enrollment_generation,trust_generation,journal_instance,counter,journal_digest,
  active_session_id,observed_at,docker_workload_capable,docker_workload_lease_until)
 SELECT a.org_id,a.id,a.enrollment_generation,a.trust_generation,gen_random_uuid(),1,sha256('preview-key-journal'),
        gen_random_uuid(),now(),true,now()+interval '5 minutes'
 FROM codename.agents a JOIN codename.targets t ON (t.org_id,t.id)=(a.org_id,a.target_id)
 WHERE a.org_id=$1 AND t.server_id=$2 AND 'workload'=ANY(a.approved_roles)`, b.org, b.server)
	require(t, worker.EnsureDockerRolloutReservations(b.ctx, scope, app, model.OperationID(operation)))
	key := ports.StepKey{OrganizationID: b.org, OperationID: ports.OperationID(operation), TrustGeneration: 1, HolderID: newFixtureID(t)}
	b.verifyPreviewRuntimeKey(t, worker, signer, key, revision, variables, versions)
	head.Open = false
	if !f.observe(t, head).Admitted {
		t.Fatal("close not admitted")
	}
	_, err = worker.DockerStepSource(b.ctx, key)
	expectCode(t, err, errcode.SECRET001)
}

func (b *imageBinding) verifyPreviewRuntimeKey(t *testing.T, worker, signer *postgres.Store, key ports.StepKey, revision, variables work.ID, versions []work.ID) {
	t.Helper()
	public := sha256.Sum256([]byte("preview recipient fixture"))
	seal := sha256.Sum256(public[:])
	payload := sha256.Sum256([]byte("preview storage fixture"))
	b.exec(t, `INSERT INTO codename.agent_sealing_keys(org_id,agent_id,enrollment_generation,key_id,public_key)
 SELECT a.org_id,a.id,a.enrollment_generation,$3,$4 FROM codename.agents a JOIN codename.targets t
 ON (t.org_id,t.id)=(a.org_id,a.target_id) WHERE a.org_id=$1 AND t.server_id=$2 AND 'workload'=ANY(a.approved_roles)`, b.org, b.server, seal[:], public[:])
	b.exec(t, `INSERT INTO codename.secret_payloads(org_id,version_id,key_id,ciphertext,purpose)
 VALUES ($1,$2,'fixture-storage',$3,'runtime')`, b.org, versions[1], payload[:])
	source, err := worker.DockerStepSource(b.ctx, key)
	require(t, err)
	bindings, err := source.RuntimeSecrets.Bindings()
	require(t, err)
	if source.Revision != revision || source.Environment == variables || len(bindings) != 1 || bindings[0].Ref != (work.RuntimeSecret{Key: "PR_API_KEY", Version: versions[1]}) {
		t.Fatal("wrong preview runtime grant or delivery mode")
	}
	binding := bindings[0]
	wrong := binding
	wrong.Ref.Version = versions[0]
	expectCode(t, worker.WithDockerSecretMaterial(b.ctx, key, source, wrong, unexpectedDockerSecretMaterial(t)), errcode.SECRET001)
	called := false
	require(t, worker.WithDockerSecretMaterial(b.ctx, key, source, binding, func(scope model.ScopeRef, pin ports.SecretVersionRef, stored ports.StorageCiphertext, recipient [32]byte) error {
		called = true
		if scope.EnvironmentID != variables || pin.VersionID != versions[1] || stored.KeyID != "fixture-storage" || recipient != public {
			t.Fatal("worker lost the dedicated storage scope or grant")
		}
		return nil
	}))
	if !called {
		t.Fatal("no material selected")
	}
	checkDockerRuntimeSecretStage(t, b.ctx, worker, signer, b.installation, key, binding, wrong, seal)
}

func TestPreviewWithoutCapacity(t *testing.T) {
	// A verified builder has finished. No workload agent has a live session.
	b, dsns := newImageBinding(t)
	f := b.setupLivePreview(t)
	head := ports.PullRequestObservation{Number: 71, Open: true, BaseRepositoryID: 34, HeadRepositoryID: 34,
		BaseBranch: "stable", Head: strings.Repeat("d", 40)}
	if !f.observe(t, head).Admitted {
		t.Fatal("preview not admitted")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	row := b.previewCandidate(t)
	if row.ApplicationRef == nil || row.EnvironmentRef == nil || row.OperationRef == nil {
		t.Fatal("missing preview")
	}
	operation, app := model.OperationID(*row.OperationRef), work.ID(*row.ApplicationRef)
	b.finalizePreview(t, f, work.ID(operation), app)
	scope, err := model.NewTenantScope(f.actor, work.ScopeEnvironment, model.ScopeRef{
		InstallationID: b.installation, OrganizationID: b.org, ProjectID: b.project, EnvironmentID: work.ID(*row.EnvironmentRef)})
	require(t, err)
	worker, err := postgres.OpenWorker(b.ctx, dsns["worker"], b.installation, 2, time.Minute)
	require(t, err)
	defer worker.Close()
	expectCode(t, worker.EnsureDockerRolloutReservations(b.ctx, scope, app, operation), errcode.RUN002)
	require(t, worker.RejectUnplacedDockerRollout(b.ctx, scope, operation))
	row = b.previewCandidate(t)
	if row.OperationPhase == nil || *row.OperationPhase != "Failed" {
		t.Fatal("verified build prevented placement refusal from settling")
	}
	head.Open = false
	if !f.observe(t, head).Admitted {
		t.Fatal("close not admitted")
	}
	require(t, b.store.ReconcilePreviewRetirements(b.ctx, b.installation))
	row = b.previewCandidate(t)
	if row.RetiredAt == nil || row.RetirementOperationRef != nil {
		t.Fatal("a release with no runtime work must retire without a synthetic stop")
	}
}
