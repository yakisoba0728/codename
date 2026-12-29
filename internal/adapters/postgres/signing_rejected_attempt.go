package postgres

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/ports"
)

// RejectedAttempt is a signed attempt of the leased step that the node refused
// without running it, with the node's signed rejection.
type RejectedAttempt struct {
	LeaseFence, ResourceFence uint64
	Policy                    uint64
	Issued, Expires           time.Time
	Nonce                     [32]byte
	Input, Signature          []byte
	KeyID                     string
	ReportBytes, ReportSig    []byte
}

// RejectedAttempt reads the signed attempt before the leased one together with
// its Rejected receipt. The reissue of a rejected step needs both.
func (tx *SigningStepTx) RejectedAttempt(ctx context.Context, attempt uint32) (RejectedAttempt, error) {
	var row RejectedAttempt
	var lease, fence, policy int64
	var nonce []byte
	err := tx.tx.QueryRow(ctx, `
SELECT i.lease_fence::bigint, i.resource_fence::bigint, i.policy_generation::bigint, i.issued_at, i.expires_at, i.nonce, i.canonical_input,
       e.signature, e.key_id, r.report_signing_bytes, r.report_signature
FROM step_signing_intents i
JOIN signed_envelopes e USING (org_id, operation_id, step_no, sequence_no)
JOIN work_receipts r USING (org_id, operation_id, step_no, sequence_no)
WHERE (i.org_id, i.operation_id, i.step_no, i.attempt) = ($1, $2, $3, $4)
  AND r.phase = 'Rejected' AND r.work_digest = i.work_digest
  AND r.report_signing_bytes IS NOT NULL AND r.report_signature IS NOT NULL
LIMIT 1`, postgresID(tx.key.OrganizationID), postgresID(ports.ID(tx.key.OperationID)), signedStepNumber(uint32(tx.key.Step)),
		signedStepNumber(attempt)).Scan(&lease, &fence, &policy, &row.Issued, &row.Expires, &nonce, &row.Input,
		&row.Signature, &row.KeyID, &row.ReportBytes, &row.ReportSig)
	if err != nil {
		return RejectedAttempt{}, rowError("could not read the rejected connector attempt", err)
	}
	if len(nonce) != len(row.Nonce) {
		return RejectedAttempt{}, ErrNotFound
	}
	row.LeaseFence, row.ResourceFence, row.Nonce = unsignedCounter(lease), unsignedCounter(fence), [32]byte(nonce)
	row.Policy = unsignedCounter(policy)
	return row, nil
}
