package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/work"
)

const dockerRuntimeDeliveryAuthority = `
stage.phase = 0 AND stage.lifecycle AND intent.resource_id = service.id AND intent.delivery_purpose = 'runtime'
AND EXISTS (
    SELECT FROM revision_secrets binding JOIN secret_versions version
        ON (version.org_id,version.id,version.purpose)=(binding.org_id,binding.version_id,binding.purpose)
    WHERE (binding.org_id,binding.revision_id,binding.service_id)=(revision.org_id,revision.id,service.id)
      AND (version.secret_id,version.id,version.purpose)=(intent.delivery_secret_id,intent.delivery_secret_version_id,intent.delivery_purpose)
      AND version.revoked_at IS NULL
)`

func dockerSigningStage(step work.StepNumber) (work.StepNumber, bool) {
	if ensure, _, delivery := work.ParseDockerSecretStep(step); delivery {
		return ensure, true
	}
	return step, false
}

func dockerSigningGroup(step work.StepNumber) (work.StepNumber, bool) {
	stage, runtimeDelivery := dockerSigningStage(step)
	logical, _, pull := work.DockerPullStep(stage)
	return logical, runtimeDelivery || pull
}

// MatchesPriorDelivery binds a journal or ended-session proof to the signed
// predecessor of this proposal, including the enrollment and resource fence.
func (tx *SigningStepTx) MatchesPriorDelivery(ctx context.Context, e ManagedStepEvidence, step work.StepNumber, attempt uint32) (bool, error) {
	var matched bool
	err := tx.tx.QueryRow(ctx, `
SELECT EXISTS (
    SELECT FROM step_signing_intents prior
    JOIN signed_envelopes USING (org_id,operation_id,step_no,sequence_no)
    JOIN step_signing_intents proposed ON
        (proposed.org_id,proposed.operation_id,proposed.target_id,proposed.agent_id,proposed.enrollment_generation,proposed.trust_generation,
         proposed.resource_id,proposed.resource_generation,proposed.delivery_secret_id,proposed.delivery_secret_version_id,proposed.delivery_purpose)
      = (prior.org_id,prior.operation_id,prior.target_id,prior.agent_id,prior.enrollment_generation,prior.trust_generation,
         prior.resource_id,prior.resource_generation,prior.delivery_secret_id,prior.delivery_secret_version_id,prior.delivery_purpose)
    WHERE (proposed.org_id,proposed.operation_id,proposed.step_no,proposed.attempt)=($1,$2,$3,$4)
      AND (prior.step_no,prior.attempt)=($5,$6) AND prior.resource_fence<proposed.resource_fence
      AND prior.role='workload' AND prior.authorized_action='DeliverSecret'
)`, postgresID(tx.key.OrganizationID), postgresID(work.ID(tx.key.OperationID)), signedStepNumber(uint32(tx.key.Step)),
		signedStepNumber(e.Lease.Attempt), signedStepNumber(uint32(step)), signedStepNumber(attempt)).Scan(&matched)
	return matched, databaseError("could not match the previous session-bound delivery", err)
}

func (tx *SigningStepTx) MatchesRuntimeSecretIntent(ctx context.Context, e ManagedStepEvidence, binding DockerSecretBinding, key work.Digest) (bool, error) {
	var matched bool
	err := tx.tx.QueryRow(ctx, `
SELECT EXISTS (
    SELECT FROM step_signing_intents
    WHERE (org_id,operation_id,step_no,attempt)=($1,$2,$3,$4)
      AND (delivery_secret_id,delivery_secret_version_id,delivery_key_id,delivery_purpose)=($5,$6,$7,'runtime')
)`, postgresID(tx.key.OrganizationID), postgresID(work.ID(tx.key.OperationID)), signedStepNumber(uint32(tx.key.Step)),
		signedStepNumber(e.Lease.Attempt), postgresID(binding.Secret), postgresID(binding.Ref.Version), key[:]).Scan(&matched)
	return matched, databaseError("could not read runtime secret signing intent", err)
}
