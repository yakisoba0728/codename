package signer

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/trust"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestCredentialExpiryAtAcceptanceRequiresManagedOrigin(t *testing.T) {
	subject, err := model.NewSubject(model.SubjectID(work.ID{1}), model.SubjectAutomation)
	if err != nil {
		t.Fatal(err)
	}
	principal := CurrentPrincipal{
		Writer: trust.API, Subject: subject, CredentialID: work.ID{2},
		Allowed: true, PolicyGeneration: 1, ExpiryCheckedAtAcceptance: true,
	}
	approval := WorkApproval{Origin: Managed, CredentialID: principal.CredentialID}
	approval.Operation.Authorization.Subject = subject
	approval.Operation.Authorization.PolicyGeneration = principal.PolicyGeneration

	now := time.Unix(100, 0)
	if !principal.allows(approval, now) {
		t.Fatal("managed work with the accepted expiry policy was refused")
	}
	approval.Origin = Trigger
	if principal.allows(approval, now) {
		t.Fatal("non-managed work with missing credential expiry was allowed")
	}
}

func TestPreviewRetirementAuthorizesOnlyTheVerifiedWorkloadStop(t *testing.T) {
	actor, err := model.NewSubject(model.SubjectID(work.ID{1}), model.SubjectSystem)
	if err != nil {
		t.Fatal(err)
	}
	a := WorkApproval{Origin: PreviewRetirement, RuntimeAction: work.ActionRetireRevision, InputDigest: work.Digest{1}}
	a.Operation.Operation.Action = "planAppScale"
	a.Operation.Authorization.Subject = actor
	a.Operation.Authorization.PolicyGeneration = 1
	a.SystemEvidence = SystemEvidence{
		Writer: trust.API, ID: work.ID{2}, VerifiedBuild: work.ID{3}, InputDigest: a.InputDigest, PolicyGeneration: 1,
	}
	if !a.allowsOrigin(work.RoleWorkload) || a.allowsOrigin(work.RoleEdge) || a.allowsOrigin(work.RoleBuilder) {
		t.Fatal("preview retirement must only reach a workload agent")
	}
	for _, alter := range []func(*WorkApproval){
		func(x *WorkApproval) { x.Operation.Operation.Action = "planAppDeploy" },
		func(x *WorkApproval) { x.SystemEvidence.VerifiedBuild = work.ID{} },
		func(x *WorkApproval) { x.SystemEvidence.ID = work.ID{} },
		func(x *WorkApproval) { x.SystemEvidence.Disabled = true },
		func(x *WorkApproval) { x.SystemEvidence.PolicyGeneration++ },
		func(x *WorkApproval) { x.RuntimeAction = work.ActionEnsureRevision },
		func(x *WorkApproval) { x.RuntimeAction = work.ActionDeliverSecret },
		func(x *WorkApproval) { x.RuntimeAction = work.ActionSetReplicas },
	} {
		other := a
		alter(&other)
		if other.allowsOrigin(work.RoleWorkload) {
			t.Fatal("unrelated action or stale evidence authorized a retirement")
		}
	}
}
