//go:build integration

package postgres_test

import (
	"crypto/ed25519"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/registry/attestation"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// The GitHub observation and the builder's verified result are supplied by
// the fixture. Use the production review, worker, signer, node journal and
// receipt pipeline for both deployment and retirement of that built image.
func TestPreviewDeploymentLifecycle(t *testing.T) {
	b, dsns := newImageBinding(t)
	f := b.setupLivePreview(t)
	head := ports.PullRequestObservation{Number: 71, Open: true, BaseRepositoryID: 34, HeadRepositoryID: 34,
		BaseBranch: "stable", Head: strings.Repeat("d", 40)}
	if !f.observe(t, head).Admitted {
		t.Fatal("preview admission failed")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	h := &hierarchyFixture{apiFixture: &b.apiFixture, admin: b.admin, signerDSN: dsns["signer"], gatewayDSN: dsns["gateway"],
		ref: model.ScopeRef{InstallationID: b.installation, OrganizationID: b.org, ProjectID: b.project}}
	h.workerDSN = dsns["worker"]
	var operation work.ID
	require(t, b.admin.QueryRow(b.ctx, `SELECT pr.environment_id::text,pr.application_id::text,p.id::text,o.id::text
 FROM codename.preview_instances pr JOIN codename.placements p ON (p.org_id,p.application_id)=(pr.org_id,pr.application_id)
 JOIN codename.operations o ON (o.org_id,o.subject_id,o.trigger_ref)=(pr.org_id,pr.application_id,pr.observation_id)
 WHERE pr.org_id=$1 AND pr.number=71`, b.org).Scan((*stringID)(&h.ref.EnvironmentID), (*stringID)(&h.app),
		(*stringID)(&h.placement), (*stringID)(&operation)))
	revision := b.finalizePreview(t, f, operation, h.app)
	lab := h.startRolloutWorker(t, revision, work.RuntimeDocker)
	lab.drive(t, operation, 0, 1)
	b.assertLivePreviewRetirement(t, f, lab, head)
}

func (b *imageBinding) setupLivePreview(t *testing.T, runtimeKeys ...string) *previewFixture {
	t.Helper()
	key := b.seedSupplyVersion(t, "PREVIEW_KEY", "source-key")
	hook := b.seedSupplyVersion(t, "PREVIEW_HOOK", "webhook")
	push := b.seedSupplyVersion(t, "PREVIEW_PUSH", "registry-push")
	b.accepted(t, b.planned(t, b.orgPath+"/sources/github/plan", server.GitHubSourcePlan{
		Name: "preview-source", AppId: "11", InstallationId: "12", RepositoryId: "34",
		ApprovedBranch: "stable", PrivateKeyRef: server.UID(key), WebhookSecretRef: server.UID(hook)}))
	source, _ := b.listed(t, b.orgPath+"/sources", "preview-source")
	b.accepted(t, b.planned(t, b.orgPath+"/registries/plan", server.RegistryPlan{
		Name: "preview-images", Origin: bindingOrigin, Repository: "binding/git", PushCredentialRef: new(server.UID(push))}))
	registry, _ := b.listed(t, b.orgPath+"/registries", "preview-images")
	b.applySpec(t, boundGitApplication("built", "stable", b.group, source, registry))
	app, _ := b.application(t, "built")
	b.seedGitDeploymentInputs(t, source, strings.Repeat("5", 40))
	path := b.orgPath + "/projects/" + b.project.String() + "/environments"
	b.accepted(t, b.planned(t, path+"/plan", map[string]any{"name": "preview-vars", "baseGeneration": 0, "protected": true}))
	variables, _ := b.listed(t, path, "preview-vars")
	b.applySpec(t, declaration("PlacementGroup", "preview-workers", map[string]any{
		"runtime": "docker", "targetRefs": []map[string]string{{"kind": "Server", "uid": b.server.String()}},
	}))
	group, _ := b.listed(t, b.orgPath+"/placement-groups", "preview-workers")
	settings := map[string]any{
		"applicationRef": app.String(), "sourceRef": source.String(), "placementGroupRef": group.String(),
		"variablesEnvironmentRef": variables.String(), "ttlSeconds": 7200, "maxActive": 3, "enabled": true, "autoDeploy": true,
	}
	if len(runtimeKeys) != 0 {
		settings["runtimeKeys"] = runtimeKeys
	}
	b.applySpec(t, declaration("PreviewGroup", "built", settings))
	actor, err := model.NewSubject(model.SubjectID(b.installation), model.SubjectSystem)
	require(t, err)
	b.exec(t, "UPDATE codename.installations SET issuance_locked=false WHERE id=$1", b.installation)
	return &previewFixture{ctx: b.ctx, admin: b.admin, store: b.store, installation: b.installation, org: b.org, source: source, actor: actor}
}

func (b *imageBinding) finalizePreview(t *testing.T, f *previewFixture, operation, app work.ID) work.ID {
	t.Helper()
	// Loading and finalizing here stands in for the build job, which can
	// only run after its step 1 outbox notice has been published. Leave
	// the finalizer's step 2 notice to the production rollout worker.
	tag, err := b.admin.Exec(b.ctx, `UPDATE codename.outbox SET published_at=clock_timestamp()
 WHERE org_id=$1 AND operation_id=$2 AND event_kind='operation.step'
 AND payload->>'step_no'='1' AND published_at IS NULL`, b.org, operation)
	require(t, err)
	if tag.RowsAffected() != 1 {
		t.Fatal("expected exactly one initial preview build notice")
	}
	intake, err := b.store.NewSupplyIntake(b.installation, f.actor, id.Random{}, attestation.OCIKeys(
		func(work.ID, work.ID, work.Generation) (ed25519.PublicKey, bool) {
			return b.signer.Public().(ed25519.PublicKey), true
		}))
	require(t, err)
	ref := ports.SupplyWorkRef{Organization: b.org, Operation: model.OperationID(operation), TrustGeneration: 1}
	job, err := intake.Load(b.ctx, ref)
	require(t, err)
	if job == nil || job.Ready || job.Application != app || job.Source.Git == nil ||
		job.Source.Git.PreviewBase != "stable" || job.Source.Git.Revision.Ref != "refs/pull/71/head" ||
		len(job.Source.Git.Builders) != 1 {
		t.Fatal("unexpected preview build approval")
	}
	supply := deploymentSupplyFixture{ctx: b.ctx, admin: b.admin, source: f.source}
	proof := supply.seedSupplyReceipt(t, *job, job.Source.Git.Builders[0].Server)
	rev, err := intake.Finalize(b.ctx, ports.SupplyResult{Ref: ref, VerifiedBuild: proof})
	require(t, err)
	return rev
}

func (b *imageBinding) assertLivePreviewRetirement(t *testing.T, f *previewFixture, lab *scaleWorker, head ports.PullRequestObservation) {
	t.Helper()
	retire := func() {
		t.Helper()
		require(t, b.store.ReconcilePreviewRetirements(b.ctx, b.installation))
	}
	retire()
	head.Open = false
	if !f.observe(t, head).Admitted {
		t.Fatal("close not observed")
	}
	retire()
	retire()
	var operation, failure string
	require(t, b.admin.QueryRow(b.ctx, `SELECT coalesce(stop_operation_id::text,''),coalesce(retire_failure,'')
 FROM codename.preview_instances WHERE org_id=$1 AND application_id=$2 AND retired_at IS NULL`, b.org, lab.app).Scan(&operation, &failure))
	if operation == "" || failure != "" {
		t.Fatalf("expected one queued retirement, reason=%q", failure)
	}
	stop, err := work.ParseID(operation)
	require(t, err)
	b.reopenDuringPreviewStop(t, f, head, stop)
	lab.driveRemoving(t, stop, 0, 0, 1)
	lab.replayRemoval(t, stop, 0)
	lab.checkStopped(t, stop, 1)
	retire()
	var count int
	require(t, b.admin.QueryRow(b.ctx, `SELECT count(*) FROM codename.preview_instances pr
 JOIN codename.applications a ON (a.org_id,a.id)=(pr.org_id,pr.application_id)
 JOIN codename.operations o ON (o.org_id,o.subject_id)=(pr.org_id,pr.application_id)
 WHERE pr.org_id=$1 AND pr.application_id=$2 AND pr.retired_at=a.archived_at AND o.authority='preview-retire'
 AND o.phase='Succeeded' AND o.confirmed_revision_ref=$3`, b.org, lab.app, lab.revision).Scan(&count))
	if count != 1 {
		t.Fatal("unexpected signed preview stop count or missing archival")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	retire()
	row := b.previewCandidate(t)
	if row.ApplicationRef == nil || work.ID(*row.ApplicationRef) == lab.app || row.RetirementGeneration != nil ||
		row.RetiredAt != nil || row.OperationRef == nil {
		t.Fatal("new preview was not admitted independently after cleanup")
	}
}

func (b *imageBinding) reopenDuringPreviewStop(t *testing.T, f *previewFixture, head ports.PullRequestObservation, stop work.ID) {
	t.Helper()
	head.Open, head.Head = true, strings.Repeat("c", 40)
	if !f.observe(t, head).Admitted {
		t.Fatal("preview reopen was not admitted")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	row := b.previewCandidate(t)
	if row.OperationRef != nil || row.ApplicationRef != nil || row.RetiredAt != nil ||
		row.RetirementGeneration == nil || *row.RetirementGeneration >= row.Generation ||
		row.RetirementOperationRef == nil || work.ID(*row.RetirementOperationRef) != stop ||
		row.RetirementOperationPhase == nil {
		t.Fatal("replacement must wait for the previous generation's signed stop")
	}
}

func (b *imageBinding) previewCandidate(t *testing.T) server.PreviewCandidate {
	t.Helper()
	app, _ := b.application(t, "built")
	var detail server.Application
	b.call(t, false, "GET", b.env+"/applications/"+app.String(), b.bearer, nil, 200, &detail)
	group := detail.Status.PreviewGroup
	if group == nil || len(group.Candidates) != 1 || group.Candidates[0].Number != 71 {
		t.Fatal("missing PR in preview group detail")
	}
	return group.Candidates[0]
}
