//go:build integration

package bootstrap

import (
	"context"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/signer"
	"github.com/codename-dev/codename/internal/cp/worker/rollout"
	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

// SignWorkFixture exercises the product signer against persisted approval and
// node evidence without starting its Unix socket.
func SignWorkFixture(ctx context.Context, store *postgres.Store, installation work.ID, keyID string,
	key signer.SigningKey, ref ports.ApprovedStepRef) (ports.SignedEnvelope, error) {
	product, err := newApprovedSigner(workEvidenceStore{store: store, installation: installation, keyID: keyID}, key)
	if err != nil {
		return ports.SignedEnvelope{}, err
	}
	return product.SignApprovedStep(ctx, ref)
}

// SubmitDockerFixture dispatches a persisted rollout command without the
// outbox loop. The worker still binds its receipt and proposes the real input.
func SubmitDockerFixture(ctx context.Context, store *postgres.Store, sign cpipc.StepSigner, app rollout.Application,
	cmd releases.Command, key ports.StepKey) error {
	dispatch := productReleaseDispatch{
		store: store, issuer: NewDeploymentIssuer(store, sign, app.Scope.Ref().InstallationID), signer: sign, holder: key.HolderID,
	}
	notice := ports.DispatchNotice{
		DispatchRef: ports.DispatchRef{OrganizationID: key.OrganizationID},
		OperationID: key.OperationID, Step: key.Step, TrustGeneration: key.TrustGeneration,
	}
	return dispatch.Submit(context.WithValue(ctx, releaseDispatchNotice{}, notice), app, cmd)
}

// RunRolloutFixture uses the production dispatch, continuation and receipt
// handlers with an in-process signer in place of the Unix socket.
func RunRolloutFixture(ctx context.Context, config WorkerConfig, stepSigner cpipc.StepSigner) error {
	return RunWorker(ctx, config, WorkerDependencies{
		productRollouts: true, Signer: stepSigner,
		Dispatch: dockerDispatch(config.Installation, work.ID(config.Principal)),
	})
}
