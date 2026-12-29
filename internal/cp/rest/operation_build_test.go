package rest

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/cp/rest/internal/representation"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestOperationListAndDetailAgreeAfterExecutorWait(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	id := work.ID{6: 0x40, 8: 0x80, 15: 1}
	for _, phase := range []model.OperationPhase{model.OperationRetryWait, model.OperationFailed, model.OperationCancelling,
		model.OperationCancelled, model.OperationPartiallyApplied, model.OperationSucceeded} {
		view := OperationView{
			Operation: ports.Operation{ID: model.OperationID(id), Generation: 1, Status: model.PhaseChange{Phase: phase}},
			Subject:   id, SubjectKind: "Operation", FailureClass: model.FailureExecutorUnavailable, CreatedAt: at, UpdatedAt: at,
		}
		if phase == model.OperationCancelled {
			view.Operation.Status.Reason = model.ReasonAIDisabled
		}
		detail, err := operationResponse(view, model.RequestID(id))
		if err != nil {
			t.Fatal(err)
		}
		row := ports.ReleaseOperation{Operation: view.Operation, Subject: id, SubjectKind: view.SubjectKind,
			CreatedAt: at, Failure: &view.FailureClass}
		if phase != model.OperationRetryWait && phase != model.OperationCancelling {
			row.FinishedAt = new(at.Add(-time.Microsecond))
		}
		listed, err := representation.ReleaseOperation(row, model.RequestID(id))
		if err != nil || listed.Metadata.ResourceVersion != detail.Metadata.ResourceVersion || listed.Metadata.UpdatedAt != at {
			t.Fatalf("%s list and detail disagree: %+v, %+v, %v", phase, listed, detail, err)
		}
		wantWait := phase == model.OperationRetryWait || phase == model.OperationFailed
		if (detail.Status.FailureClass != nil) != wantWait || (len(detail.Status.Conditions) != 0) != wantWait {
			t.Fatalf("%s executor wait: %+v", phase, detail.Status)
		}
		if phase == model.OperationCancelled && deref(detail.Status.Reason) != "ai-disabled" {
			t.Fatal("cancellation reason was lost")
		}
	}
}

func TestOperationBuildProblemsUseRecordedCode(t *testing.T) {
	id := work.ID{6: 0x40, 8: 0x80, 15: 1}
	for _, tc := range []struct {
		class          string
		recorded, want errcode.Code
	}{
		{"user_build", errcode.BUILD001, errcode.BUILD001},
		{"resource", errcode.BUILD002, errcode.BUILD002},
		{"resource", "", errcode.RUN002},
	} {
		body, err := operationResponse(OperationView{Operation: ports.Operation{ID: model.OperationID(id),
			Status: model.PhaseChange{Phase: model.OperationFailed}}, Subject: id, SubjectKind: "Operation",
			FailureCode: tc.recorded, FailureClass: tc.class}, model.RequestID(id))
		if err != nil {
			t.Fatal(err)
		}
		p := body.Status.Problem
		if p == nil || p.Code != string(tc.want) || p.Status != 422 || p.Retryable || p.OperationRef == nil ||
			work.ID(*p.OperationRef) != id || p.Detail != p.Title || *body.Status.FailureClass != tc.class {
			t.Fatalf("operation problem for %s = %+v", tc.want, p)
		}
		if tc.recorded != "" && (p.Remedies == nil || len(*p.Remedies) != 1 || (*p.Remedies)[0].Action != "fixInput") {
			t.Fatalf("build remedies = %+v", p.Remedies)
		}
	}
	for _, code := range []errcode.Code{errcode.BUILD001, errcode.BUILD002} {
		p, err := errcode.ToProblem(code, id.String())
		if err != nil || p.Code != errcode.PLATFORM001 || p.Status != 500 {
			t.Fatalf("HTTP fallback for %s = %+v, %v", code, p, err)
		}
	}
}

// A rollout whose candidate missed its readiness deadline on its own unready
// reports reads as Failed with user_health and no problem body: no stable code
// established the failure (E2E-06 ruling R-2·R-3).
func TestOperationUserHealthFailureHasNoProblem(t *testing.T) {
	id := work.ID{6: 0x40, 8: 0x80, 15: 2}
	body, err := operationResponse(OperationView{Operation: ports.Operation{ID: model.OperationID(id),
		Status: model.PhaseChange{Phase: model.OperationFailed}}, Subject: id, SubjectKind: "Operation",
		FailureClass: model.FailureUserHealth}, model.RequestID(id))
	if err != nil {
		t.Fatal(err)
	}
	if body.Status == nil || body.Status.Phase != "Failed" || body.Status.FailureClass == nil ||
		*body.Status.FailureClass != "user_health" || body.Status.Problem != nil {
		t.Fatalf("user health failure = %+v", body.Status)
	}
}

func TestOperationVersionTracksStateAndIgnoresRequestID(t *testing.T) {
	id := work.ID{6: 0x40, 8: 0x80, 15: 1}
	view := OperationView{Operation: ports.Operation{ID: model.OperationID(id), Generation: 1,
		Status: model.PhaseChange{Phase: model.OperationFailed}}, Subject: id, SubjectKind: "Operation", FailureCode: errcode.BUILD001, FailureClass: "user_build"}
	first, err := operationResponse(view, model.RequestID(id))
	if err != nil {
		t.Fatal(err)
	}
	id[15]++
	second, err := representation.ReleaseOperation(ports.ReleaseOperation{Operation: view.Operation, Subject: view.Subject, SubjectKind: view.SubjectKind,
		Failure: &view.FailureClass, FailureCode: string(view.FailureCode)}, model.RequestID(id))
	if err != nil {
		t.Fatal(err)
	}
	if first.Metadata.ResourceVersion == "" || first.Metadata.ResourceVersion != second.Metadata.ResourceVersion ||
		first.Status.Problem == nil || second.Status.Problem == nil || first.Status.Problem.Code != second.Status.Problem.Code ||
		first.Status.Problem.RequestId == second.Status.Problem.RequestId {
		t.Fatalf("operation response mismatch: %+v %+v", first, second)
	}
	view.FailureCode = errcode.BUILD002
	changed, err := operationResponse(view, model.RequestID(id))
	if err != nil || changed.Metadata.ResourceVersion == first.Metadata.ResourceVersion {
		t.Fatalf("operation version did not change: %v", err)
	}
}
