package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func deliveryEvidence(mutate func(*heldIntentEvidence)) heldIntentEvidence {
	evidence := heldIntentEvidence{Step: 100, Attempt: 1, Action: "DeliverSecret", Class: "unknown", CurrentIdentity: true, Quiescent: true,
		Delivery: heldDeliveryEvidence{Role: "workload", Receipted: true, CurrentSession: true, Usable: true, SealCurrent: true,
			heldDeliveryBinding: heldDeliveryBinding{Secret: work.ID{1}, Version: work.ID{2}, Purpose: work.RuntimeSecretPurpose, SealKey: work.Digest{3}}}}
	mutate(&evidence)
	return evidence
}

// N3 R-8: a human retry of a delivery is offered only where no automatic
// confirmation applies, and the reviewed binding names what it may carry.
func TestHeldDeliveryRetryConditions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*heldIntentEvidence)
		ok     bool
	}{
		{"현재 세션의 영수증으로 결과 불명", func(*heldIntentEvidence) {}, true},
		{"registry-pull 전달", func(e *heldIntentEvidence) { e.Delivery.Purpose = "registry-pull" }, true},
		{"이전 세션 확정은 자동 경로", func(e *heldIntentEvidence) { e.Class, e.Delivery.CurrentSession = "superseded", false }, false},
		{"미수락 입증은 자동 경로", func(e *heldIntentEvidence) {
			e.Class, e.Delivery.Receipted, e.Delivery.CurrentSession = "unaccepted", false, false
		}, false},
		{"영수증이 없으면 재시도 후보 아님", func(e *heldIntentEvidence) { e.Delivery.Receipted, e.Delivery.CurrentSession = false, false }, false},
		{"시크릿 버전 폐기", func(e *heldIntentEvidence) { e.Delivery.Usable = false }, false},
		{"봉인 키 교체", func(e *heldIntentEvidence) { e.Delivery.SealCurrent = false }, false},
		{"빌더 대상 전달은 새 단계", func(e *heldIntentEvidence) { e.Delivery.Role = "builder" }, false},
		{"신원이 현재가 아님", func(e *heldIntentEvidence) { e.CurrentIdentity = false }, false},
	} {
		evidence := deliveryEvidence(tc.mutate)
		hold, err := reviewHeldIntents(model.OperationID(work.ID{9}), []heldIntentEvidence{evidence}, deploy.Retry)
		if tc.ok {
			if err != nil || hold.Retry.Action != work.ActionDeliverSecret || hold.Retry.Delivery != evidence.Delivery.heldDeliveryBinding {
				t.Errorf("%s: 재시도 결속 %+v, 오류 %v", tc.name, hold.Retry, err)
			}
			continue
		}
		if !errors.Is(err, errcode.REQ006) {
			t.Errorf("%s: 재시도를 허용했거나 오류 코드가 다릅니다: %v", tc.name, err)
		}
	}
	superseded := deliveryEvidence(func(e *heldIntentEvidence) { e.Class = "superseded" })
	if _, err := reviewHeldIntents(model.OperationID(work.ID{9}), []heldIntentEvidence{superseded}, deploy.Skip); err != nil {
		t.Errorf("확정된 전달은 건너뛰기를 막으면 안 됩니다: %v", err)
	}
}

func TestHeldRetryBindingKeepsOtherActionsUnchanged(t *testing.T) {
	body, err := json.Marshal(heldRetryBinding{Attempt: 1, Action: work.ActionEnsureRevision})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "Delivery") {
		t.Fatalf("다른 동작의 검토 digest가 바뀌었습니다: %s", body)
	}
	if heldAction("DeliverSecret") != work.ActionDeliverSecret {
		t.Fatal("DeliverSecret이 재시도 해제 동작으로 등록되지 않았습니다")
	}
}

func TestHeldDeliveryReviewNamesTheSecretWithoutItsValue(t *testing.T) {
	evidence := deliveryEvidence(func(e *heldIntentEvidence) { e.Delivery.SecretKey = "APP_TOKEN" })
	detail := describeHeldIntents([]heldIntentEvidence{evidence}, deploy.Retry)
	if !strings.Contains(detail, "APP_TOKEN") || !strings.Contains(detail, work.RuntimeSecretPurpose) {
		t.Fatalf("검토 문구에 시크릿 이름과 용도가 없습니다: %s", detail)
	}
}
