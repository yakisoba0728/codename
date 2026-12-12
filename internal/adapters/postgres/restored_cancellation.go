package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

// The cancellation worker can find an unresolved release command or provider
// attempt without a signed node step. Bind those exact rows to the stop review.
// A restore never authorizes reissuing any of the old work.
func (db *tenantTx) reviewRestoredCancellation(ctx context.Context, op model.OperationID, intents []heldIntentEvidence,
	resolution deploy.Resolution) (deploymentHold, bool, error) {
	var generation int64
	var commands, attempts []byte
	var step int32
	ref := db.session.scope.Ref()
	err := db.raw.QueryRow(ctx, `SELECT o.trust_generation::bigint,
		(SELECT coalesce(jsonb_agg(jsonb_build_array(c.run_id,c.phase,encode(c.command_digest,'hex')) ORDER BY c.run_id),'[]'::jsonb)
		 FROM release_command_runs c WHERE (c.org_id,c.operation_id)=(o.org_id,o.id) AND c.phase IN ('Pending','ResultUnknown')),
		(SELECT coalesce(jsonb_agg(jsonb_build_array(s.step_no,s.provider_attempt,encode(s.work_digest,'hex')) ORDER BY s.step_no),'[]'::jsonb)
		 FROM operation_steps s WHERE (s.org_id,s.operation_id)=(o.org_id,o.id)
		 AND s.completed_at IS NULL AND s.provider_attempt_started_at IS NOT NULL),
		coalesce((SELECT min(s.step_no) FROM operation_steps s WHERE (s.org_id,s.operation_id)=(o.org_id,o.id)
		 AND s.completed_at IS NULL),1)::integer
	FROM operations o JOIN organizations org ON org.id=o.org_id JOIN installations i ON i.id=org.installation_id
	WHERE (o.org_id,o.id,o.project_id,o.environment_id,i.id)=($1,$2,$3,$4,$5)
	  AND o.subject_kind='Application' AND o.phase='Held' AND o.reason='result-unknown'
	  AND o.cancel_requested_at IS NOT NULL AND o.finished_at IS NULL AND o.trust_generation<i.trust_generation
	  AND NOT i.restore_locked AND NOT i.upgrade_failed_locked AND i.issuance_lock_reason IS DISTINCT FROM 'cp-history-regressed'`,
		db.org(), postgresID(work.ID(op)), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), postgresID(ref.InstallationID)).
		Scan(&generation, &commands, &attempts, &step)
	if errors.Is(err, pgx.ErrNoRows) {
		return deploymentHold{}, false, nil
	}
	if err != nil {
		return deploymentHold{}, false, databaseError("could not review interrupted cancellation", err)
	}
	var hold deploymentHold
	if len(intents) > 0 || (string(commands) == "[]" && string(attempts) == "[]") {
		hold, err = reviewHeldIntents(op, intents, resolution)
		if err != nil {
			return deploymentHold{}, true, err
		}
	} else {
		hold = deploymentHold{Parent: op, Step: work.StepNumber(unsignedStepNumber(step)), Reason: model.ReasonResultUnknown}
	}
	hold.RestoredFrom = work.Generation(unsignedCounter(generation))
	payload, err := json.Marshal([]any{op, generation, hold.Evidence, json.RawMessage(commands), json.RawMessage(attempts)})
	if err != nil {
		return deploymentHold{}, true, err
	}
	hold.Evidence = sha256.Sum256(payload)
	hold.Review = fmt.Sprintf("복원 전 세대 %d의 취소 작업입니다. 대상과 외부 명령의 실제 반영 여부를 확인하세요. %s", generation, hold.Review)
	return hold, true, nil
}

// The child has already been locked in the current generation. Only its
// approved stop may close this exact historical parent, never resume it.
func (db *tenantTx) lockHeldStop(ctx context.Context, parent ports.StepKey, hold deploymentHold) (sqlgen.LockStepOperationRow, error) {
	if hold.RestoredFrom == 0 {
		return db.store.lockOperation(ctx, db.queries, parent)
	}
	var state sqlgen.LockStepOperationRow
	if hold.RestoredFrom >= parent.TrustGeneration || hold.reason() != model.ReasonResultUnknown || parent.OperationID != hold.Parent {
		return state, errcode.PLAN003
	}
	state, err := db.queries.LockStepOperation(ctx, sqlgen.LockStepOperationParams{
		OrgID: db.org(), OperationID: postgresID(work.ID(parent.OperationID)), InstallationID: postgresID(db.store.installation),
		TrustGeneration: signedStepGeneration(uint64(hold.RestoredFrom)),
	})
	if err != nil {
		return state, requiredLookupError(err)
	}
	if state.WritesLocked {
		return state, ErrWritesLocked
	}
	if !state.CancelRequestedAt.Valid || state.TrustGeneration != signedStepGeneration(uint64(parent.TrustGeneration)) {
		return state, errcode.PLAN003
	}
	return state, nil
}
