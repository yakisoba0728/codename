package postgres

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// An ordinary branch observation is never accepted as authority to build
// preview code. The group controller created this binding in its transaction.
func checkPreviewAuthority(ctx context.Context, tx pgx.Tx, org, app, observation pgtype.UUID, base string, revision ports.SourceRevision, secrets []ports.SupplySecret) error {
	number, ok := validate.PullHeadNumber(string(revision.Ref))
	if !ok || !observation.Valid || !validate.GitBranch(base) {
		return errcode.AUTH002
	}
	versions, err := previewRuntimeVersions(secrets)
	if err != nil {
		return err
	}
	var valid bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM preview_instances
 WHERE org_id=$1 AND application_id=$2 AND observation_id=$3 AND number=$4
 AND source_id=$5 AND head_sha=$6 AND base_branch=$7 AND expires_at>clock_timestamp()
 AND revoked_at IS NULL AND retired_at IS NULL AND runtime_versions=$8::jsonb)`, org, app, observation, number,
		postgresID(work.ID(revision.Source)), revision.Commit, base, versions).Scan(&valid)
	if err != nil {
		return databaseError("could not verify preview authority", err)
	}
	if !valid {
		return errcode.PLAN003
	}
	return nil
}

func (db *tenantTx) triggerSnapshot(ctx context.Context, app sqlgen.ReadTriggeredAppsRow, head ports.SourceRevision, observation work.ID) (deploy.Snapshot, error) {
	input := deploy.Request{BaseGeneration: work.Generation(unsignedCounter(app.Generation)), Git: &deploy.GitInput{SourceSHA: head.Commit}}
	if _, pull := validate.PullHeadNumber(string(head.Ref)); !pull {
		return db.planSourceDeployment(ctx, app.ID.Bytes, input)
	}
	row, err := db.queries.ReadDeploymentSource(ctx, sqlgen.ReadDeploymentSourceParams{
		OrgID: db.org(), ProjectID: app.ProjectID, EnvironmentID: app.EnvironmentID, ID: app.ID,
	})
	if err != nil {
		return deploy.Snapshot{}, sourceLookup(err)
	}
	source, err := db.deploymentSource(ctx, app.ID.Bytes, row, input)
	if err != nil {
		return deploy.Snapshot{}, err
	}
	if err := db.bindPreviewSource(ctx, app.ID, postgresID(observation), head, &source); err != nil {
		return deploy.Snapshot{}, err
	}
	return db.deploymentSnapshot(ctx, app.ID.Bytes, work.ID{}, nil, nil, &source)
}

func (db *tenantTx) bindPreviewSource(ctx context.Context, app, observation pgtype.UUID, head ports.SourceRevision, source *ports.DeploymentSource) error {
	git := source.Git
	if git == nil || git.Revision.Source != head.Source || git.Revision.Commit != head.Commit || len(git.Build.Secrets) != 0 ||
		len(git.Build.Args) != 0 || source.PullCredential != (work.ID{}) {
		return errcode.AUTH002
	}
	base, ok := strings.CutPrefix(string(git.Revision.Ref), "refs/heads/")
	if !ok {
		return errcode.AUTH002
	}
	if err := checkPreviewAuthority(ctx, db.raw, db.org(), app, observation, base, head, source.Secrets); err != nil {
		return err
	}
	git.PreviewBase, git.Revision = base, head
	return nil
}

// Both the API and signer compare these exact version identifiers against
// the admission snapshot. None of these bindings is build material.
func previewRuntimeVersions(secrets []ports.SupplySecret) (map[string]work.ID, error) {
	versions := make(map[string]work.ID, len(secrets))
	keys := make([]string, 0, len(secrets))
	for _, pin := range secrets {
		if pin.Binding.Purpose != work.RuntimeSecretPurpose || pin.Service == (work.ID{}) ||
			pin.Binding.SecretID == (work.ID{}) || pin.Binding.VersionID == (work.ID{}) || pin.Generation == 0 {
			return nil, errcode.AUTH002
		}
		keys = append(keys, pin.Name)
		versions[pin.Name] = pin.Binding.VersionID
	}
	if !ports.ValidPreviewRuntimeKeys(keys) {
		return nil, errcode.AUTH002
	}
	return versions, nil
}
