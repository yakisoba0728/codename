package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type heldRetryBinding struct {
	Attempt           int32
	WorkDigest        work.Digest
	Agent, Target     work.ID
	Trust, Enrollment int64
	Action            work.ActionKind
	// Delivery is set only for a secret delivery, so other actions keep their review digest.
	Delivery heldDeliveryBinding `json:",omitzero"`
}

// heldDeliveryBinding fixes what a retried delivery may carry. The work digest
// does not cover the sealed ciphertext, so these identities are bound instead.
type heldDeliveryBinding struct {
	Secret, Version work.ID
	Purpose         string
	SealKey         work.Digest
}

type heldIntentEvidence struct {
	Step              int32
	Attempt           int32
	Sequence          int64
	Agent, Target     work.ID
	Trust, Enrollment int64
	WorkDigest        work.Digest
	Class, Action     string
	CurrentIdentity   bool
	Quiescent         bool
	RetryAfter        int64                `json:"-"`
	Rejected          bool                 `json:"-"` // Both terminal receipts retain the reviewed "confirmed" class.
	Delivery          heldDeliveryEvidence `json:"-"`
}

// heldDeliveryEvidence is what a held secret delivery adds to the intent.
type heldDeliveryEvidence struct {
	Role string
	heldDeliveryBinding
	// Receipted: a node receipt of the delivery exists. CurrentSession: that
	// receipt was published in the node's current verified session.
	Receipted, CurrentSession bool
	// Usable: the secret version is unrevoked and still bound to this target.
	// SealCurrent: the sealing key the delivery used is still the node's current one.
	Usable, SealCurrent bool
	SecretKey           string
}

// sessionBoundDelivery reports a delivery to a work node. Its only effect is a
// sealed value the node keeps for one session; builder deliveries are not bound.
func (e heldDeliveryEvidence) sessionBound() bool {
	return e.Role == "workload" && (e.Purpose == work.RuntimeSecretPurpose || e.Purpose == "registry-pull")
}

const provedUnacceptedIntent = `NOT EXISTS (SELECT FROM work_receipts report
    WHERE (report.org_id,report.operation_id,report.step_no,report.sequence_no)=(i.org_id,i.operation_id,i.step_no,i.sequence_no))
AND EXISTS (SELECT FROM agent_progress_checkpoints checkpoint
    WHERE (checkpoint.org_id,checkpoint.agent_id,checkpoint.trust_generation,checkpoint.enrollment_generation)=
          (i.org_id,i.agent_id,i.trust_generation,i.enrollment_generation)
      AND checkpoint.journal_proven_at > i.expires_at + interval '5 seconds')`

// Report bytes carry the signing session as plain text, so a delivery whose
// receipt lacks the node's current session was reported by a session that has
// ended. The reverse proves nothing: a replay re-signs older receipts in the
// current session.
const heldDeliveryReceiptSession = `LEFT JOIN LATERAL (
    SELECT r.report_signing_bytes AS bytes FROM work_receipts r
    WHERE (r.org_id,r.operation_id,r.step_no,r.sequence_no)=(i.org_id,i.operation_id,i.step_no,i.sequence_no)
      AND r.phase IN ('Accepted','ResultUnknown')
    ORDER BY (r.phase='ResultUnknown') DESC LIMIT 1
) deciding ON true
LEFT JOIN agent_progress_checkpoints cp ON (cp.org_id,cp.agent_id,cp.trust_generation,cp.enrollment_generation)=
    (i.org_id,i.agent_id,i.trust_generation,i.enrollment_generation)
CROSS JOIN LATERAL (SELECT i.authorized_action='DeliverSecret' AND i.role='workload'
    AND i.delivery_purpose IN ('runtime','registry-pull') AS bound,
    deciding.bytes IS NOT NULL AS receipted,
    deciding.bytes IS NOT NULL AND cp.active_session_id IS NOT NULL
        AND position(convert_to(cp.active_session_id::text,'UTF8') IN deciding.bytes)>0 AS current_session) receipt`

// endedSessionIntent is the same fact for an intent aliased i outside the
// evidence read: its deciding receipt was reported by a session that is no
// longer the node's current verified one.
const endedSessionIntent = `EXISTS (SELECT FROM agent_progress_checkpoints cp,
    LATERAL (SELECT r.report_signing_bytes AS bytes FROM work_receipts r
        WHERE (r.org_id,r.operation_id,r.step_no,r.sequence_no)=(i.org_id,i.operation_id,i.step_no,i.sequence_no)
          AND r.phase IN ('Accepted','ResultUnknown')
        ORDER BY (r.phase='ResultUnknown') DESC LIMIT 1) deciding
    WHERE (cp.org_id,cp.agent_id,cp.trust_generation,cp.enrollment_generation)=
          (i.org_id,i.agent_id,i.trust_generation,i.enrollment_generation)
      AND cp.active_session_id IS NOT NULL
      AND position(convert_to(cp.active_session_id::text,'UTF8') IN deciding.bytes)=0)`

func readHeldIntentEvidence(ctx context.Context, tx pgx.Tx, org work.ID, op model.OperationID) ([]heldIntentEvidence, error) {
	rows, err := tx.Query(ctx, `
SELECT i.step_no,i.attempt,i.sequence_no::bigint,i.agent_id,i.target_id,
    i.trust_generation::bigint,i.enrollment_generation::bigint,s.work_digest::bytea,
CASE
    WHEN terminal.phase IS NOT NULL THEN 'confirmed'
    WHEN `+provedUnacceptedIntent+` THEN 'unaccepted'
    WHEN receipt.bound AND receipt.receipted AND NOT receipt.current_session AND cp.active_session_id IS NOT NULL THEN 'superseded'
    WHEN NOT identity.current THEN 'fenced'
    ELSE 'unknown'
END, i.authorized_action, identity.current, pause.until_at <= statement_timestamp(),
    greatest(0,ceil(extract(epoch FROM pause.until_at-statement_timestamp())))::bigint,
    terminal.phase IS NOT DISTINCT FROM 'Rejected' AS rejected,
    i.role::text,coalesce(i.delivery_purpose,''),i.delivery_secret_id,i.delivery_secret_version_id,i.delivery_key_id,
    receipt.receipted,receipt.current_session,
    coalesce(i.delivery_secret_id IS NOT NULL AND EXISTS (SELECT FROM secret_versions v
        WHERE (v.org_id,v.id,v.secret_id,v.purpose)=(i.org_id,i.delivery_secret_version_id,i.delivery_secret_id,i.delivery_purpose)
          AND v.revoked_at IS NULL AND CASE i.delivery_purpose
            WHEN 'runtime' THEN EXISTS (SELECT FROM revision_secrets b
                WHERE (b.org_id,b.service_id,b.version_id,b.purpose)=(i.org_id,i.resource_id,v.id,'runtime'))
            WHEN 'registry-pull' THEN EXISTS (SELECT FROM approved_registry_pulls a
                JOIN registry_accounts reg ON (reg.org_id,reg.id,reg.generation,reg.pull_version_id)=
                    (a.org_id,a.registry_id,a.registry_generation,a.version_id)
                WHERE (a.org_id,a.operation_id,a.version_id)=(i.org_id,i.operation_id,v.id))
            ELSE false END),false),
    coalesce(i.delivery_key_id IS NOT NULL AND EXISTS (SELECT FROM agent_sealing_keys k
        WHERE (k.org_id,k.agent_id,k.enrollment_generation,k.key_id)=(i.org_id,i.agent_id,i.enrollment_generation,i.delivery_key_id)
          AND k.retired_at IS NULL AND k.revoked_at IS NULL),false)
FROM step_signing_intents i
JOIN signed_envelopes e USING (org_id,operation_id,step_no,sequence_no)
JOIN operation_steps s USING (org_id,operation_id,step_no)
JOIN agents a ON (a.org_id,a.id)=(i.org_id,i.agent_id)
JOIN organizations o ON o.id=i.org_id
JOIN installations installation ON installation.id=o.installation_id
LEFT JOIN LATERAL (
    SELECT r.phase FROM work_receipts r
    WHERE (r.org_id,r.operation_id,r.step_no,r.sequence_no)=(i.org_id,i.operation_id,i.step_no,i.sequence_no)
      AND r.phase IN ('Completed','Rejected')
    ORDER BY (r.phase='Completed') DESC LIMIT 1
) terminal ON true
CROSS JOIN LATERAL (SELECT a.revoked_at IS NULL AND a.approved_at IS NOT NULL AND
    (a.trust_generation,a.enrollment_generation)=(i.trust_generation,i.enrollment_generation)
    AND installation.trust_generation=i.trust_generation AS current) identity
CROSS JOIN LATERAL (SELECT i.expires_at + CASE WHEN i.authorized_action='RunBuild'
    THEN interval '20 minutes 5 seconds' ELSE interval '35 seconds' END AS until_at) pause
`+heldDeliveryReceiptSession+`
WHERE (i.org_id,i.operation_id)=($1,$2) AND s.completed_at IS NULL
ORDER BY i.step_no,i.attempt`, postgresID(org), postgresID(work.ID(op)))
	if err != nil {
		return nil, databaseError("could not read held intent evidence", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (heldIntentEvidence, error) {
		var evidence heldIntentEvidence
		var digest, seal []byte
		var secret, version pgtype.UUID
		delivery := &evidence.Delivery
		err := row.Scan(&evidence.Step, &evidence.Attempt, &evidence.Sequence, &evidence.Agent, &evidence.Target,
			&evidence.Trust, &evidence.Enrollment, &digest, &evidence.Class, &evidence.Action, &evidence.CurrentIdentity,
			&evidence.Quiescent, &evidence.RetryAfter, &evidence.Rejected,
			&delivery.Role, &delivery.Purpose, &secret, &version, &seal, &delivery.Receipted, &delivery.CurrentSession,
			&delivery.Usable, &delivery.SealCurrent)
		if err != nil {
			return evidence, err
		}
		if len(digest) != len(evidence.WorkDigest) || (len(seal) != 0 && len(seal) != len(delivery.SealKey)) {
			return evidence, errcode.PLATFORM001
		}
		evidence.WorkDigest = work.Digest(digest)
		delivery.Secret, delivery.Version, delivery.SealKey = secret.Bytes, version.Bytes, digestValue(seal)
		return evidence, nil
	})
	return result, databaseError("could not read held intent evidence", err)
}

func (db *tenantTx) reviewUnknownEffect(ctx context.Context, op model.OperationID, resolution deploy.Resolution) (deploymentHold, error) {
	ref := db.session.scope.Ref()
	evidence, err := readHeldIntentEvidence(ctx, db.raw, ref.OrganizationID, op)
	if err != nil {
		return deploymentHold{}, err
	}
	if err := readHeldSecretKeys(ctx, db.raw, ref.OrganizationID, evidence); err != nil {
		return deploymentHold{}, err
	}
	checker := db.store.heldQuarantine
	if db.store.role == API {
		checker = func(ctx context.Context, identity ports.IdentityQuarantineRef) (bool, error) {
			return heldIdentityQuarantined(ctx, db.raw, identity)
		}
	}
	if err := fenceQuarantinedHeldIntents(ctx, ref, evidence, checker); err != nil {
		return deploymentHold{}, err
	}
	if resolution == deploy.Skip || resolution == deploy.Rollback {
		if hold, restored, err := db.reviewRestoredCancellation(ctx, op, evidence, resolution); err != nil || restored {
			return hold, err
		}
	}
	return reviewHeldIntents(op, evidence, resolution)
}

// readHeldSecretKeys names the delivered secrets for the review text.
func readHeldSecretKeys(ctx context.Context, tx pgx.Tx, org work.ID, evidence []heldIntentEvidence) error {
	for index := range evidence {
		delivery := &evidence[index].Delivery
		if delivery.Secret == (work.ID{}) {
			continue
		}
		err := tx.QueryRow(ctx, `SELECT secret_key FROM secret_refs WHERE (org_id,id)=($1,$2)`,
			postgresID(org), postgresID(delivery.Secret)).Scan(&delivery.SecretKey)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return databaseError("could not read the delivered secret name", err)
		}
	}
	return nil
}

func fenceQuarantinedHeldIntents(ctx context.Context, scope model.ScopeRef, evidence []heldIntentEvidence,
	checker ports.IdentityQuarantineChecker) error {
	if checker == nil {
		return nil
	}
	for index := range evidence {
		intent := &evidence[index]
		latest := index+1 == len(evidence) || evidence[index+1].Step != intent.Step
		if (intent.Class == "confirmed" && (!intent.Rejected || !latest)) || !intent.CurrentIdentity || !intent.Quiescent {
			continue
		}
		quarantined, err := checker(ctx, ports.IdentityQuarantineRef{InstallationID: scope.InstallationID, OrganizationID: scope.OrganizationID,
			AgentID: intent.Agent, TrustGeneration: work.Generation(unsignedCounter(intent.Trust)),
			EnrollmentGeneration: work.Generation(unsignedCounter(intent.Enrollment))})
		if err != nil {
			return err
		}
		if quarantined {
			intent.CurrentIdentity = false
			if intent.Class == "unknown" {
				intent.Class = "fenced"
			}
		}
	}
	return nil
}

func reviewHeldIntents(op model.OperationID, evidence []heldIntentEvidence, resolution deploy.Resolution) (deploymentHold, error) {
	if len(evidence) == 0 {
		return deploymentHold{}, errcode.WithDetail(errcode.REQ006, "보류 단계의 효과를 확인 중입니다. 대상 노드를 재연결하여 영수증을 기다리세요.")
	}
	latest := evidence[len(evidence)-1]
	unresolved := false
	for _, intent := range evidence {
		if !intent.Quiescent {
			return deploymentHold{}, errcode.WithDetail(errcode.REQ006, fmt.Sprintf("단계 %d의 대상 %s이 정지할 때까지 %d초 기다리세요.", intent.Step, intent.Target, intent.RetryAfter))
		}
		if resolution == deploy.Retry {
			if intent.Step != latest.Step || (!intent.Rejected && (intent.Class == "confirmed" || !intent.CurrentIdentity)) {
				return deploymentHold{}, errcode.WithDetail(errcode.REQ006, fmt.Sprintf("단계 %d의 대상 %s은 같은 시도로 이어갈 수 없습니다. 영수증을 확인하거나 안전한 경우 건너뛰기·되돌리기를 선택하세요.", intent.Step, intent.Target))
			}
			unresolved = unresolved || !intent.Rejected
		} else if intent.Class == "unknown" {
			return deploymentHold{}, errcode.WithDetail(errcode.REQ006, fmt.Sprintf("단계 %d의 대상 %s을 재연결하여 영수증을 기다리거나 에이전트 교체 뒤 해제하세요.", intent.Step, intent.Target))
		}
	}
	var retry heldRetryBinding
	if resolution == deploy.Retry {
		var err error
		retry, err = bindHeldIntentRetry(latest, unresolved)
		if err != nil {
			return deploymentHold{}, err
		}
	}
	body, err := json.Marshal(evidence)
	if err != nil {
		return deploymentHold{}, err
	}
	return deploymentHold{Parent: op, Step: work.StepNumber(unsignedStepNumber(evidence[0].Step)), Reason: model.ReasonResultUnknown, Retry: retry,
		Evidence: sha256.Sum256(body), Review: describeHeldIntents(evidence, resolution)}, nil
}

func bindHeldIntentRetry(latest heldIntentEvidence, unresolved bool) (heldRetryBinding, error) {
	if !unresolved || !latest.CurrentIdentity {
		return heldRetryBinding{}, errcode.WithDetail(errcode.REQ006, "최신 시도의 신원과 미결 효과를 확인하세요. 안전한 경우 건너뛰거나 되돌리세요.")
	}
	action := heldAction(latest.Action)
	if action == 0 {
		return heldRetryBinding{}, errcode.WithDetail(errcode.REQ006, "이 단계는 기존 동작의 재실행 규칙을 따릅니다.")
	}
	binding := heldRetryBinding{Attempt: latest.Attempt, WorkDigest: latest.WorkDigest, Agent: latest.Agent,
		Target: latest.Target, Trust: latest.Trust, Enrollment: latest.Enrollment, Action: action}
	if action == work.ActionDeliverSecret {
		delivery, err := bindDeliveryRetry(latest)
		if err != nil {
			return heldRetryBinding{}, err
		}
		binding.Delivery = delivery
	}
	return binding, nil
}

// bindDeliveryRetry admits a human retry only where no automatic confirmation
// applies. A delivery whose receipt came from an ended session, or that the
// node journal proved unaccepted, continues with the next delivery round;
// issuing the same step key again as well would deliver the secret twice.
func bindDeliveryRetry(latest heldIntentEvidence) (heldDeliveryBinding, error) {
	delivery := latest.Delivery
	switch {
	case !delivery.sessionBound():
		return heldDeliveryBinding{}, errcode.WithDetail(errcode.REQ006, "빌더 대상 전달은 빌드를 다시 실행할 때 새 단계로 보냅니다.")
	case latest.Class == "unaccepted" || latest.Class == "superseded":
		return heldDeliveryBinding{}, errcode.WithDetail(errcode.REQ006, "이 전달은 효과가 없음이 확인되어 다음 전달 단계로 이어집니다. 노드 재연결을 기다리세요.")
	case !delivery.Receipted || !delivery.CurrentSession:
		return heldDeliveryBinding{}, errcode.WithDetail(errcode.REQ006, "현재 세션의 영수증으로 결과 불명이 확인된 전달만 재시도할 수 있습니다. 안전한 경우 건너뛰기·되돌리기를 선택하세요.")
	case !delivery.Usable:
		return heldDeliveryBinding{}, errcode.WithDetail(errcode.REQ006, "시크릿 버전이 폐기되었거나 바뀌었습니다. 건너뛰기·되돌리기를 선택하세요.")
	case !delivery.SealCurrent:
		return heldDeliveryBinding{}, errcode.WithDetail(errcode.REQ006, "노드의 봉인 키가 바뀌어 같은 전달을 이어갈 수 없습니다. 건너뛰기·되돌리기를 선택하세요.")
	}
	return delivery.heldDeliveryBinding, nil
}

func describeHeldIntents(evidence []heldIntentEvidence, resolution deploy.Resolution) string {
	detail := ""
	for _, intent := range evidence {
		label := map[string]string{"confirmed": "확정", "unaccepted": "미수락 입증", "superseded": "이전 세션 확정",
			"fenced": "쓰기 주체 차단", "unknown": "노드 결과 불명"}[intent.Class]
		detail += fmt.Sprintf("단계 %d 시도 %d 대상 %s %s. ", intent.Step, intent.Attempt, intent.Target, label)
		if intent.Action == "DeliverSecret" && intent.Delivery.SecretKey != "" {
			// Only the name and purpose are shown; the sealed value never leaves the control plane.
			detail += fmt.Sprintf("전달 시크릿 %s(%s). ", intent.Delivery.SecretKey, intent.Delivery.Purpose)
		}
	}
	if resolution == deploy.Rollback {
		detail += "마지막 정상 리비전과 사용 가능한 시크릿을 확인했습니다. "
	}
	if resolution == deploy.Retry {
		return detail + "같은 단계 키로 재시도합니다. 적용 MFA가 필요합니다."
	}
	return detail + "별도 승인과 적용 MFA가 필요합니다."
}

func heldAction(action string) work.ActionKind {
	switch action {
	case "EnsureRevision":
		return work.ActionEnsureRevision
	case "RetireRevision":
		return work.ActionRetireRevision
	case "SetReplicas":
		return work.ActionSetReplicas
	case "ApplyRoute":
		return work.ActionApplyRoute
	case "DeliverSecret":
		return work.ActionDeliverSecret
	default:
		return 0
	}
}

func appliedHeldRetry(ctx context.Context, q *sqlgen.Queries, key ports.StepKey, prior int32, digest work.Digest) (heldRetryBinding, error) {
	body, err := q.ReadAppliedHeldRetry(ctx, sqlgen.ReadAppliedHeldRetryParams{
		OrgID: postgresID(key.OrganizationID), OperationID: postgresID(work.ID(key.OperationID)),
		StepNo: signedStepNumber(uint32(key.Step)), Attempt: prior, Source: heldSource(key.OperationID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return heldRetryBinding{}, nil
	}
	if err != nil {
		return heldRetryBinding{}, databaseError("could not read applied held retry", err)
	}
	var reviewed []deploymentHold
	if json.Unmarshal(body, &reviewed) != nil || len(reviewed) != 1 || reviewed[0].Parent != key.OperationID ||
		reviewed[0].Reason != model.ReasonResultUnknown || reviewed[0].Step != key.Step ||
		reviewed[0].Retry.Attempt != prior || reviewed[0].Retry.WorkDigest != digest {
		return heldRetryBinding{}, nil
	}
	return reviewed[0].Retry, nil
}

// insertHeldRetryIntent preserves the original effect and its resource fence.
func insertHeldRetryIntent(ctx context.Context, tx pgx.Tx, lease ports.LeaseFence, input stepIntent, raw []byte) (bool, error) {
	if lease.Attempt <= 1 {
		return false, nil
	}
	key := lease.Key
	prior := signedStepNumber(lease.Attempt - 1)
	retry, err := appliedHeldRetry(ctx, sqlgen.New(tx), key, prior, lease.WorkDigest)
	if err != nil || retry.Attempt == 0 {
		return false, err
	}
	if retry.Agent != input.Agent || retry.Target != input.Target || retry.Trust != signedStepGeneration(uint64(key.TrustGeneration)) ||
		retry.Enrollment != signedStepGeneration(input.Enrollment) || retry.Action != heldAction(input.Action) ||
		retry.Delivery != input.Delivery {
		return true, errcode.PLAN003
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return true, err
	}
	issued := time.Now().UTC().Truncate(time.Microsecond)
	created, err := tx.Exec(ctx, `
INSERT INTO step_signing_intents (org_id,operation_id,step_no,sequence_no,attempt,target_id,agent_id,role,
    resource_id,resource_generation,resource_fence,work_digest,nonce,authorized_action,canonical_input,
    issued_at,expires_at,policy_generation,enrollment_generation,trust_generation,lease_fence,
    delivery_key_id,delivery_secret_id,delivery_secret_version_id,delivery_purpose)
SELECT i.org_id,i.operation_id,i.step_no,$5::integer::bigint,$5::integer,i.target_id,i.agent_id,i.role,
    i.resource_id,i.resource_generation,i.resource_fence,i.work_digest,$6,i.authorized_action,i.canonical_input,
    $7,$8,i.policy_generation,i.enrollment_generation,i.trust_generation,$9,
    i.delivery_key_id,i.delivery_secret_id,i.delivery_secret_version_id,i.delivery_purpose
FROM step_signing_intents i
JOIN resource_fences f ON (f.org_id,f.target_id,f.resource_id,f.resource_generation,f.fence_token,f.work_digest)=
    (i.org_id,i.target_id,i.resource_id,i.resource_generation,i.resource_fence,i.work_digest)
WHERE (i.org_id,i.operation_id,i.step_no,i.attempt)=($1,$2,$3,$4)
  AND (i.resource_id,i.resource_generation,i.canonical_input,i.policy_generation,i.authorized_action)=($10,$11,$12,$13,$14)
  AND (i.delivery_secret_id IS NULL
       OR ((i.delivery_key_id,i.delivery_secret_id,i.delivery_secret_version_id,i.delivery_purpose)=($15::bytea,$16::uuid,$17::uuid,$18::text)))`, postgresID(key.OrganizationID), postgresID(work.ID(key.OperationID)),
		signedStepNumber(uint32(key.Step)), prior, signedStepNumber(lease.Attempt), nonce[:], issued,
		issued.Add(min(25*time.Second, lease.ExpiresAt.Sub(issued))), signedStepGeneration(uint64(lease.Token)),
		postgresID(input.Resource), signedStepGeneration(input.Generation), raw, signedStepGeneration(input.Policy), input.Action,
		input.Delivery.SealKey[:], postgresID(input.Delivery.Secret), postgresID(input.Delivery.Version), input.Delivery.Purpose)
	if err != nil {
		return true, databaseError("could not record held retry intent", err)
	}
	if created.RowsAffected() != 1 {
		return true, errcode.PLAN003
	}
	return true, nil
}
