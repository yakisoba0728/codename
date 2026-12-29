package postgres

import (
	"testing"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestRestrictProjectReadUsesGrantBeforePagination(t *testing.T) {
	grant, other := work.ID{1}, work.ID{2}
	q := ports.HierarchyQuery{Scope: model.ScopeRef{InstallationID: work.ID{8}, OrganizationID: work.ID{9}}, Kind: "Project", Limit: 2, After: work.ID{3}}
	out, err := restrictProjectRead("listProject", q, grant)
	if err != nil || out.ID != grant || out.After != q.After || out.Limit != q.Limit {
		t.Fatal("project filter or cursor lost")
	}
	q.ID = other
	if _, err := restrictProjectRead("getProject", q, grant); err == nil {
		t.Fatal("foreign project accepted")
	}
	q.Kind, q.Scope.ProjectID = "Application", other
	if _, err := restrictProjectRead("getApp", q, grant); err == nil {
		t.Fatal("foreign app parent accepted")
	}
	q.Scope.ProjectID = grant
	if _, err := restrictProjectRead("getApp", q, grant); err != nil {
		t.Fatal(err)
	}
	for _, action := range []model.Action{"listEnv", "getAppLogs", "listOperations", "listSecrets", "listAudit", "listMember", "planAppRestart", "createToken", "revokeMember", "unknown"} {
		if _, err := restrictProjectRead(action, q, grant); err == nil {
			t.Fatalf("project read authorized %s", action)
		}
	}
}

func TestMembershipChangeNeverTargetsSelfOrElevates(t *testing.T) {
	actor, _ := model.NewSubject(model.SubjectID{3}, model.SubjectHuman)
	ref := model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}}
	scope, _ := model.NewTenantScope(actor, work.ScopeOrganization, ref)
	user := work.ID{4}
	c := ports.MembershipChange{Scope: scope, IdempotencyKey: "key", BaseGeneration: 1, Invitation: work.ID{5}, Project: work.ID{6}, User: user, TokenMAC: work.Digest{7},
		Intent: ports.ActionIntent{Action: "createMemberInvitation", Digest: work.Digest{8}, Resource: ports.ScopedResource{Scope: ref, Resource: work.ResourceRef{ID: user}}}}
	if !validMembershipChange(c) {
		t.Fatal("valid invitation refused")
	}
	c.User = work.ID(actor.ID())
	c.Intent.Resource.Resource.ID = c.User
	for _, action := range []model.Action{"revokeMember", "createMemberInvitation", "grantAdmin", "acceptMemberInvitation"} {
		c.Intent.Action = action
		if validMembershipChange(c) {
			t.Fatalf("invalid self action accepted: %s", action)
		}
	}
	c.Intent.Action = "acceptMemberInvitation"
	c.Intent.Resource.Resource.ID = c.Invitation
	if !validMembershipChange(c) {
		t.Fatal("recipient could not accept")
	}
	c.User = user
	if validMembershipChange(c) {
		t.Fatal("different recipient could accept")
	}
}
