package postgres

import (
	"testing"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
)

func TestDeliveryConfirmationRechecksLockedOperation(t *testing.T) {
	var held sqlgen.LockStepOperationRow
	held.Phase = sqlgen.OperationPhaseHeld
	held.Reason.Valid = true
	held.Reason.String = string(model.ReasonResultUnknown)
	if !awaitingDeliveryConfirmation(held) {
		t.Fatal("미확인 전달 보류가 정산 대상에서 제외됐습니다")
	}
	for name, change := range map[string]func(*sqlgen.LockStepOperationRow){
		"cancelled": func(row *sqlgen.LockStepOperationRow) { row.CancelRequestedAt.Valid = true },
		"finished":  func(row *sqlgen.LockStepOperationRow) { row.FinishedAt.Valid = true },
		"resumed":   func(row *sqlgen.LockStepOperationRow) { row.Phase = sqlgen.OperationPhasePrepare },
		"policy":    func(row *sqlgen.LockStepOperationRow) { row.Reason.String = string(model.ReasonPolicyChanged) },
		"no reason": func(row *sqlgen.LockStepOperationRow) { row.Reason.Valid = false },
	} {
		current := held
		change(&current)
		if awaitingDeliveryConfirmation(current) {
			t.Errorf("%s: 후보 조회 뒤 변경된 상태를 무시했습니다", name)
		}
	}
}
