//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

func TestDockerRuntimeSecretSessionDelivery(t *testing.T) {
	checkSessionDelivery(t, newHeldDeliveryFixture)
}

func TestDockerRegistryPullSessionDelivery(t *testing.T) {
	checkSessionDelivery(t, newHeldPullFixture)
}

func checkSessionDelivery(t *testing.T, fixture func(*testing.T, string) *heldDeliveryFixture) {
	t.Helper()
	t.Run("journal_boundary", func(t *testing.T) {
		f := fixture(t, strings.Repeat("79", 32))
		f.checkJournalBoundary(t)
	})
	t.Run("new_enrollment", func(t *testing.T) {
		f := fixture(t, strings.Repeat("7a", 32))
		f.receipt(t, f.currentSession(t))
		require(t, f.reviewRetry(t, deploy.Retry))
		_, err := f.admin.Exec(f.ctx, `UPDATE codename.agents SET enrollment_generation=enrollment_generation+1
WHERE (org_id,id)=($1,$2)`, f.delivery.OrganizationID, f.agent(t))
		require(t, err)
		expectCode(t, f.reviewRetry(t, deploy.Retry), errcode.REQ006)
		f.assertNoReissue(t)
	})
	t.Run("retired_key", func(t *testing.T) {
		f := fixture(t, strings.Repeat("7b", 32))
		f.receipt(t, f.currentSession(t))
		f.rotateSealKey(t, false)
		expectCode(t, f.reviewRetry(t, deploy.Retry), errcode.REQ006)
		f.assertNoReissue(t)
	})
	t.Run("revoked_after_release", func(t *testing.T) {
		f := fixture(t, strings.Repeat("7c", 32))
		f.receipt(t, f.currentSession(t))
		require(t, f.reviewRetry(t, deploy.Retry))
		f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
		_, err := f.admin.Exec(f.ctx, `UPDATE codename.secret_versions SET revoked_at=now()
WHERE (org_id,id)=($1,$2)`, f.delivery.OrganizationID, f.binding.Ref.Version)
		require(t, err)
		_, err = f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
		if f.purpose == work.RuntimeSecretPurpose {
			expectCode(t, err, errcode.SECRET001)
		} else {
			expectCode(t, err, errcode.WORK001)
		}
		if f.intents(t) != 1 {
			t.Fatal("the applied retry revived a revoked version")
		}
	})
	t.Run("fence_changed_after_release", func(t *testing.T) {
		f := fixture(t, strings.Repeat("7d", 32))
		f.receipt(t, f.currentSession(t))
		f.applyRetry(t, f.binding.Secret, f.binding.Ref.Version, f.seal)
		_, err := f.admin.Exec(f.ctx, `UPDATE codename.resource_fences f SET fence_token=f.fence_token+1
FROM codename.step_signing_intents i WHERE (i.org_id,i.operation_id,i.step_no)=($1,$2,$3)
  AND (f.org_id,f.target_id,f.resource_id)=(i.org_id,i.target_id,i.resource_id)`,
			f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step)
		require(t, err)
		_, err = f.worker.PrepareDockerStep(f.ctx, f.delivery, f.input)
		expectCode(t, err, errcode.PLAN003)
		if f.intents(t) != 1 {
			t.Fatal("the applied retry took a new resource fence")
		}
	})
}

func (f *heldDeliveryFixture) assertNoReissue(t *testing.T) {
	t.Helper()
	require(t, f.worker.ReconcileHeldReceipts(f.ctx, f.scope))
	if operationPhase(t, f.ctx, f.admin, f.delivery) != "Held" || f.intents(t) != 1 {
		t.Fatal("the held delivery advanced without current authority")
	}
}

// At expiry + 5 s the node may still accept the envelope. Only a later
// proof in the same enrollment permits a fresh round, even without a reconnect.
func (f *heldDeliveryFixture) checkJournalBoundary(t *testing.T) {
	t.Helper()
	session := f.currentSession(t)
	setProof := func(extraMicros int) {
		t.Helper()
		_, err := f.admin.Exec(f.ctx, `UPDATE codename.agent_progress_checkpoints c
SET journal_proven_counter=c.counter,journal_proven_at=i.expires_at+interval '5 seconds'+$4::integer*interval '1 microsecond'
FROM codename.step_signing_intents i WHERE (i.org_id,i.operation_id,i.step_no)=($1,$2,$3)
  AND (c.org_id,c.agent_id,c.enrollment_generation,c.trust_generation)=(i.org_id,i.agent_id,i.enrollment_generation,i.trust_generation)`,
			f.delivery.OrganizationID, f.delivery.OperationID, f.delivery.Step, extraMicros)
		require(t, err)
	}
	setProof(0)
	f.assertNoReissue(t)
	f.checkUnacceptedEvidence(t, false)
	setProof(1)
	f.checkUnacceptedEvidence(t, true)
	expectCode(t, f.reviewRetry(t, deploy.Retry), errcode.REQ006)
	f.checkAtomicResume(t)
	if f.currentSession(t) != session {
		t.Fatal("journal confirmation unexpectedly replaced the session")
	}
	next := f.delivery
	if f.purpose == work.RuntimeSecretPurpose {
		next.Step, _ = work.NextDockerSecretStep(f.delivery.Step)
	} else {
		next.Step, _ = work.DockerPullSteps(0, true)
	}
	fence, err := f.worker.PrepareDockerStep(f.ctx, next, f.deliveryInput(next.Step))
	require(t, err)
	if fence.Attempt != 1 || f.intents(t) != 1 {
		t.Fatal("journal confirmation reused the old attempt")
	}
	require(t, f.signer.InSigningStep(f.ctx, f.install, next, func(tx *postgres.SigningStepTx) error {
		evidence := postgres.ManagedStepEvidence{Lease: fence}
		for _, attempt := range []uint32{1, 2} {
			match, err := tx.MatchesPriorDelivery(f.ctx, evidence, f.delivery.Step, attempt)
			if err != nil {
				return err
			}
			if match != (attempt == 1) {
				return errors.New("the signer did not bind the exact signed predecessor")
			}
		}
		return nil
	}))
}

func (f *heldDeliveryFixture) checkUnacceptedEvidence(t *testing.T, want bool) {
	t.Helper()
	var worker, signer bool
	if f.purpose == work.RuntimeSecretPurpose {
		stages, _, err := f.worker.DockerSecretStages(f.ctx, f.ensure, 1)
		require(t, err)
		worker = stages[0].Unaccepted
	} else {
		stage, _, err := f.worker.ImagePullStages(f.ctx, f.ensure, f.delivery.Step, f.ensure.Step)
		require(t, err)
		worker = stage.Unaccepted
	}
	require(t, f.signer.InSigningStep(f.ctx, f.install, f.delivery, func(tx *postgres.SigningStepTx) error {
		if f.purpose == work.RuntimeSecretPurpose {
			stages, err := tx.DockerSecretStages(f.ctx, f.ensure.Step, 1)
			if err == nil {
				signer = stages[0].Unaccepted
			}
			return err
		}
		stage, err := tx.ImagePullStage(f.ctx, f.delivery.Step, "DeliverSecret")
		signer = stage.Unaccepted
		return err
	}))
	if worker != want || signer != want {
		t.Fatalf("unaccepted evidence: worker=%t signer=%t want=%t", worker, signer, want)
	}
}

func (f *heldDeliveryFixture) checkAtomicResume(t *testing.T) {
	t.Helper()
	f.worker.ConfigureRolloutContinuation(func(context.Context, pgx.Tx, ports.DispatchNotice) error {
		return errors.New("fixture queue unavailable")
	})
	if err := f.worker.ReconcileHeldReceipts(f.ctx, f.scope); err == nil || operationPhase(t, f.ctx, f.admin, f.delivery) != "Held" {
		t.Fatal("failed enqueue did not roll back the hold transition")
	}
	var notices []ports.DispatchNotice
	f.worker.ConfigureRolloutContinuation(func(_ context.Context, _ pgx.Tx, n ports.DispatchNotice) error {
		notices = append(notices, n)
		return nil
	})
	require(t, f.worker.ReconcileHeldReceipts(f.ctx, f.scope))
	require(t, f.worker.ReconcileHeldReceipts(f.ctx, f.scope))
	if operationPhase(t, f.ctx, f.admin, f.delivery) != "Prepare" || len(notices) != 1 ||
		notices[0].OperationID != f.delivery.OperationID || notices[0].OrganizationID != f.delivery.OrganizationID ||
		notices[0].TrustGeneration != f.delivery.TrustGeneration || notices[0].Step != 1 {
		t.Fatalf("expected exactly one notice for the first logical Prepare, got %+v", notices)
	}
}
