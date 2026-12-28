package representation

import (
	"math"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type OperationView struct {
	Operation                     ports.Operation
	Subject, Release, Application work.ID
	SubjectKind, FailureClass     string
	FailureCode                   errcode.Code
	CreatedAt, UpdatedAt          time.Time
	Reclaims                      []ports.ReclaimStep
}

func ReleaseOperation(row ports.ReleaseOperation, requestID model.RequestID) (server.Operation, error) {
	view := OperationView{Operation: row.Operation, Subject: row.Subject, SubjectKind: row.SubjectKind,
		Release: row.Release, CreatedAt: row.CreatedAt, UpdatedAt: row.CreatedAt, FailureCode: errcode.Code(row.FailureCode)}
	if row.FinishedAt != nil {
		view.UpdatedAt = clock.Latest(row.CreatedAt, *row.FinishedAt)
	}
	if row.Failure != nil {
		view.FailureClass = *row.Failure
	}
	return Operation(view, requestID)
}

func optionalUID(value work.ID) *server.UID {
	if value == (work.ID{}) {
		return nil
	}
	return new(server.UID(value))
}

func setOperationFailure(status *server.OperationStatus, view *OperationView, requestID model.RequestID) error {
	op := view.Operation
	// Cancellation can move a waiting operation directly out of RetryWait
	// without an executor acquiring the step and clearing the wait marker.
	if view.FailureClass == model.FailureExecutorUnavailable &&
		op.Status.Phase != model.OperationRetryWait && op.Status.Phase != model.OperationFailed {
		return nil
	}
	if view.FailureClass != "" {
		status.FailureClass = new(view.FailureClass)
	}
	if op.Status.Phase == model.OperationFailed && (view.FailureCode == errcode.BUILD001 || view.FailureCode == errcode.BUILD002) {
		problem, err := errcode.BuildProblem(view.FailureCode, work.ID(requestID).String())
		if err != nil {
			return err
		}
		operation := server.UID(op.ID)
		status.Problem = &server.Problem{Type: problem.Type, Code: string(problem.Code), Status: problem.Status,
			Title: problem.Title, Detail: problem.Detail, OperationRef: &operation, RequestId: server.UID(requestID),
			Retryable: problem.Retryable, Instance: problem.Instance, Remedies: &[]server.Remedy{{Action: "fixInput"}}}
		return nil
	}
	switch view.FailureClass {
	case model.FailureResourceUnavailable:
		problem, err := errcode.ToProblem(resourceUnavailableCode(view.FailureCode), work.ID(requestID).String())
		if err != nil {
			return err
		}
		operation := server.UID(op.ID)
		status.Problem = &server.Problem{Type: problem.Type, Code: string(problem.Code), Status: problem.Status,
			Title: problem.Title, Detail: problem.Detail, OperationRef: &operation, RequestId: server.UID(requestID), Retryable: problem.Retryable, Instance: problem.Instance}
	case model.FailureExecutorUnavailable:
		status.Conditions = append(status.Conditions, server.Condition{Type: "ExecutorAvailable", Status: server.ConditionStatusFalse,
			Reason: "ExecutorUnavailable", LastTransitionTime: view.UpdatedAt})
	case model.FailureProviderUnavailable:
		status.Conditions = append(status.Conditions, server.Condition{Type: "ProviderAvailable", Status: server.ConditionStatusFalse,
			Reason: "ProviderUnavailable", LastTransitionTime: view.UpdatedAt})
	}
	return nil
}

func Operation(view OperationView, requestID model.RequestID) (server.Operation, error) {
	op := view.Operation
	if op.Generation > math.MaxInt64 {
		return server.Operation{}, errcode.PLATFORM001
	}
	ref := server.SubjectRef{Kind: server.SubjectRefKind(view.SubjectKind), Uid: server.UID(view.Subject)}
	if ref.Kind == "resource" {
		ref = server.SubjectRef{Kind: "Operation", Uid: server.UID(op.ID)}
	}
	status := &server.OperationStatus{Phase: server.OperationPhase(op.Status.Phase), ReleaseRef: optionalUID(view.Release),
		Conditions: []server.Condition{}}
	if op.Status.Reason != "" {
		reason := server.OperationStatusReason(op.Status.Reason)
		status.Reason = &reason
	}
	if err := setOperationFailure(status, &view, requestID); err != nil {
		return server.Operation{}, err
	}
	if op.Status.Reason == model.ReasonRiskEscalated {
		problem, err := errcode.ToProblem(errcode.PLAN003, work.ID(requestID).String())
		if err != nil {
			return server.Operation{}, err
		}
		title := "승인 뒤 위험 상향"
		detail := op.Status.Detail
		if detail == "" {
			detail = title
		}
		operationID := server.UID(op.ID)
		status.Problem = &server.Problem{
			Type: problem.Type, Code: string(problem.Code), Status: problem.Status,
			Title: title, Detail: detail, Retryable: problem.Retryable, Instance: problem.Instance,
			RequestId: server.UID(requestID), OperationRef: &operationID,
		}
	}
	status.Conditions = appendReclaimConditions(status.Conditions, view.Reclaims)
	plan := optionalUID(work.ID(op.PlanID))
	if op.Action == "releaseAgentQuarantine" || op.Action == "approveEnrollment" {
		plan = nil
	}
	body := server.Operation{ApiVersion: "codename.example/v1alpha1", Kind: "Operation",
		Metadata: server.ScopedMetadata{Uid: server.UID(op.ID), Name: work.ID(op.ID).String(),
			Org: optionalUID(op.Scope.OrganizationID), Project: optionalUID(op.Scope.ProjectID),
			Environment: optionalUID(op.Scope.EnvironmentID), Generation: server.Generation(op.Generation),
			CreatedAt: view.CreatedAt, UpdatedAt: view.UpdatedAt},
		Spec:   server.OperationSpec{Type: string(op.Action), PlanRef: plan, SubjectRef: ref},
		Status: status}
	// A repeated read gets a new request ID, but the operation did not change.
	stable := *status
	if status.Problem != nil {
		problem := *status.Problem
		problem.RequestId, problem.Instance = server.UID{}, ""
		stable.Problem = &problem
	}
	versioned := body
	versioned.Status = &stable
	var err error
	body.Metadata.ResourceVersion, err = Version(versioned)
	return body, err
}

func resourceUnavailableCode(code errcode.Code) errcode.Code {
	if code == errcode.RES002 {
		return code
	}
	return errcode.RUN002
}
