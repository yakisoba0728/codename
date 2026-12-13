//go:build linux && integration

package queue_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/pki"
	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/signing"
	"github.com/codename-dev/codename/internal/cp/local/upgrade"
	"github.com/codename-dev/codename/internal/domain/operations"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestUPINV06UpgradeDefersVerifiedReceipt(t *testing.T) {
	f := setup(t, "river")
	// The shared seed is a new installation. This test starts with a running
	// installation that has already issued work before the upgrade begins.
	exec(t, f.ctx, f.admin, "UPDATE installations SET issuance_locked=false WHERE id=$1", installation.String())
	n := f.newOperation(t, 53, 1, true)
	must(t, f.accept(t, n, nil))
	lease, err := f.worker.Acquire(f.ctx, key(n, holderA))
	must(t, err)
	f.signedIntent(t, lease)
	receipt, private := f.upgradeReceipt(t, lease)
	processor := operations.ReceiptProcessor{
		Inbox: f.worker,
		VerifyInTx: func(ctx context.Context, tx ports.TenantTx, org ports.ID, frame []byte) (ports.VerifiedReceipt, error) {
			return (signing.NodeReceipts{Authorities: tx.(ports.ReceiptAuthorities)}).VerifyReceipt(ctx, org, frame)
		},
	}
	scope := tenant(t, orgA)
	process := func(wantProcessed bool, wantErr error) {
		t.Helper()
		processed, err := processor.Process(f.ctx, scope)
		expect(t, err, wantErr)
		if processed != wantProcessed || (err != nil && !postgres.RetryableScanError(err)) {
			t.Fatalf("processed=%t err=%v, want processed=%t and any error retryable", processed, err, wantProcessed)
		}
	}
	push := func(r *workcodec.Receipt, signer ed25519.PrivateKey) {
		t.Helper()
		input, err := workcodec.SigningInput(r)
		must(t, err)
		r.ReportProof.Signature = ed25519.Sign(signer, input)
		frame, err := workcodec.Canonical(r)
		must(t, err)
		must(t, f.gateway.InsertReceipt(f.ctx, orgA, frame))
	}
	push(receipt, private)
	process(true, nil)
	var accepted bool
	must(t, f.admin.QueryRow(f.ctx, `SELECT EXISTS (SELECT FROM work_receipts
		WHERE operation_id=$1 AND phase='Accepted')`, ports.ID(n.OperationID).String()).Scan(&accepted))
	if !accepted {
		t.Fatal("the pre-upgrade receipt was not accepted")
	}

	// The worker first sees these queued reports while the upgrade holds writes.
	receipt.ReceiptPhase, receipt.ObservedGeneration = workcodec.Completed, 1
	receipt.ResourceIds = []string{resource.String()}
	receipt.ReportProof.ReportSequence, receipt.ReportProof.JournalCounter = 2, 2
	wrongGeneration := workcodec.Clone(receipt)
	wrongGeneration.TrustGeneration++
	push(wrongGeneration, private)
	_, stranger, err := ed25519.GenerateKey(nil)
	must(t, err)
	push(workcodec.Clone(receipt), stranger)
	push(receipt, private)

	recovery, err := postgres.Open(f.ctx, f.dsns["recovery"], postgres.Recovery, 1)
	must(t, err)
	defer recovery.Close()
	fence := upgrade.DatabaseFence{Store: recovery, Installation: installation}
	audit := upgrade.Audit{ID: holderB, Action: upgrade.Started, Version: "v1.1.0", Stage: "backup"}
	record := func(uint64) error { return nil }
	must(t, fence.Begin(f.ctx, audit, false, record))
	scan := func(want ports.ID) {
		t.Helper()
		org, _, err := f.worker.NextDispatchBatch(f.ctx, time.Minute)
		must(t, err)
		if org != want {
			t.Fatalf("next organization = %v, want %v", org, want)
		}
	}
	scan(orgA)
	process(true, nil) // Wrong generation.
	process(true, nil) // Invalid signature.
	process(false, postgres.ErrWritesLocked)
	f.checkUpgradeReceipt(t, n, 1, 0)
	scan(ports.ID{}) // No immediate retry of the pending frame.

	// The lease expires during the upgrade. The next scan confirms the late
	// completion once, even if the agent resends it after losing the ack.
	exec(t, f.ctx, f.admin, "UPDATE operation_steps SET lease_expires_at=now()-interval '1 second' WHERE operation_id=$1",
		ports.ID(n.OperationID).String())
	audit.Action, audit.Stage = upgrade.Succeeded, "health"
	must(t, fence.Finish(f.ctx, audit, false, record))
	exec(t, f.ctx, f.admin, "UPDATE dispatch_organizations SET next_check_at=now() WHERE org_id=$1", orgA.String())
	scan(orgA)
	process(true, nil)
	process(false, nil)
	f.checkUpgradeReceipt(t, n, 0, 1)
	push(receipt, private)
	process(true, nil)
	f.checkUpgradeReceipt(t, n, 0, 1)
}

func (f *fixture) upgradeReceipt(t *testing.T, lease ports.LeaseFence) (*workcodec.Receipt, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	must(t, err)
	now := time.Now()
	root, rootKey, err := pki.CreateRoot(now.Add(-time.Hour), 4*time.Hour)
	must(t, err)
	ca, err := pki.New(root, rootKey)
	must(t, err)
	peer := ports.PeerIdentity{InstallationID: installation, OrganizationID: orgA, AgentID: agent, TargetID: target}
	issued, _, err := ca.Issue(peer, 1, 1, [32]byte(public), now.Add(-time.Minute), now.Add(time.Hour))
	must(t, err)
	chain, err := x509.ParseCertificates(issued.ChainDER)
	must(t, err)
	fingerprint := sha256.Sum256(public)
	exec(t, f.ctx, f.admin, "UPDATE agents SET public_key_fingerprint=$1 WHERE id=$2", fingerprint[:], agent.String())
	exec(t, f.ctx, f.admin, `INSERT INTO agent_certificates
		(org_id,agent_id,serial,trust_generation,enrollment_generation,certificate_chain_der,issued_at,expires_at,activated_at)
		VALUES ($1,$2,$3,1,1,$4,$5,$6,now())`, orgA.String(), agent.String(), chain[0].SerialNumber.Bytes(),
		issued.ChainDER, chain[0].NotBefore, chain[0].NotAfter)
	exec(t, f.ctx, f.admin, `INSERT INTO resource_fences (org_id,target_id,resource_id,resource_generation,fence_token,work_digest)
		VALUES ($1,$2,$3,1,1,$4)`, orgA.String(), target.String(), resource.String(), lease.WorkDigest[:])
	challenge := work.SessionChallenge(session)
	return &workcodec.Receipt{
		OperationId: ports.ID(lease.Key.OperationID).String(), Step: uint32(lease.Key.Step), Sequence: 1,
		Attempt: lease.Attempt, LeaseFence: uint64(lease.Token), WorkDigest: lease.WorkDigest[:],
		AgentId: agent.String(), TargetId: target.String(), TrustGeneration: 1, EnrollmentGeneration: 1,
		ResourceGeneration: 1, ResourceFence: 1, ReceiptPhase: workcodec.Accepted,
		ReportProof: &workcodec.ReportProof{AgentId: agent.String(), SessionId: session.String(), KeyId: hex.EncodeToString(fingerprint[:]),
			SessionChallenge: challenge[:], JournalCounter: 1, ReportSequence: 1},
	}, private
}

func (f *fixture) checkUpgradeReceipt(t *testing.T, n ports.DispatchNotice, wantPending, wantCompleted int) {
	t.Helper()
	var pending, denied, completed, confirmed int
	must(t, f.admin.QueryRow(f.ctx, `SELECT
		(SELECT count(*) FROM receipt_inbox WHERE processed_at IS NULL),
		(SELECT count(*) FROM audit_events WHERE action='agent.receipt' AND result='denied' AND safe_fields->>'code'='E-AGENT-003'),
		(SELECT count(*) FROM work_receipts WHERE operation_id=$1 AND phase='Completed'),
		(SELECT count(*) FROM audit_events WHERE operation_id=$1 AND action='operation.result-confirmed')`,
		ports.ID(n.OperationID).String()).Scan(&pending, &denied, &completed, &confirmed))
	done, _ := f.state(t, n)
	if pending != wantPending || denied != 2 || completed != wantCompleted || confirmed != wantCompleted || done != (wantCompleted == 1) {
		t.Fatalf("pending=%d denied=%d completed=%d confirmed=%d step done=%t", pending, denied, completed, confirmed, done)
	}
}
