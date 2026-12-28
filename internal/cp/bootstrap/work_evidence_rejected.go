package bootstrap

import (
	"context"
	"errors"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/signer"
	"github.com/codename-dev/codename/internal/domain/trust"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

// rejectedAttempt is the evidence for the second attempt of a step whose first
// attempt the node refused without running it, such as a rejected discard or
// runtime delivery. The signer requires the signed first attempt and the
// node's signed Rejected receipt of it. Without them it denies the lease, so
// the attempt stays unsigned and the node never sees it.
func (e *workEvidence) rejectedAttempt(ctx context.Context) (signer.Attempts, error) {
	attempt := e.evidence.Lease.Attempt - 1
	prior, err := e.tx.RejectedAttempt(ctx, attempt)
	if errors.Is(err, postgres.ErrNotFound) {
		return signer.Attempts{}, nil
	}
	if err != nil {
		return signer.Attempts{}, err
	}
	receipt, err := agentwire.DecodeCommittedReceipt(prior.ReportBytes, prior.ReportSig)
	if err != nil || receipt.GetReportProof() == nil {
		return signer.Attempts{}, trust.ErrDenied
	}
	session, err := work.ParseID(receipt.GetReportProof().GetSessionId())
	if err != nil {
		return signer.Attempts{}, trust.ErrDenied
	}
	row := e.evidence
	// A compensation can be reissued under a new session policy. Verify
	// the previous signature against the generation it actually carried.
	row.Policy = prior.Policy
	row.Lease.Attempt, row.Lease.Token = attempt, work.ResourceFence(prior.LeaseFence)
	row.Issued, row.Expires, row.Nonce = prior.Issued, prior.Expires, prior.Nonce
	row.Signature, row.SigningKeyID = prior.Signature, prior.KeyID
	earlier := *e
	earlier.resource.Fence = work.ResourceFence(prior.ResourceFence)
	signed, err := earlier.restoreWork(row)
	if err != nil {
		return signer.Attempts{}, err
	}
	encoded, err := agentwire.Encode(receipt)
	if err != nil {
		return signer.Attempts{}, err
	}
	return signer.Attempts{Latest: ports.SignedEnvelope(ports.NewWirePayload(signed)), Receipt: ports.SignedReport(ports.NewWirePayload(encoded)),
		ReportSession: signer.ReportSession{Writer: trust.Signer, TargetID: e.node.TargetID, KeyID: receipt.GetReportProof().GetKeyId(),
			Challenge: ports.SessionChallenge(work.SessionChallenge(session)),
			Ref: ports.AgentSessionRef{SessionID: session, AgentID: e.node.AgentID, TrustGeneration: e.node.TrustGeneration,
				EnrollmentGeneration: e.node.EnrollmentGeneration}}}, nil
}
