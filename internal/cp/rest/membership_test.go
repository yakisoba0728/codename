package rest

import (
	"testing"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestOrganizationRoleIsScopedToCurrentHumanRepresentation(t *testing.T) {
	ref := model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}}
	project := work.ID{3}
	row := ports.HierarchyRecord{ID: ref.OrganizationID, Name: "org", Generation: 1, Version: 1, MembershipRole: "member", ReadProject: project}
	admin, _ := model.NewSubject(model.SubjectID{4}, model.SubjectHuman)
	token, _ := model.NewSubject(model.SubjectID{5}, model.SubjectAutomation)
	source := []ports.HierarchyRecord{row}
	first, err := organizationView(ref, organizationRole(source, admin)[0])
	if err != nil || first.Status.MembershipRole == nil || *first.Status.MembershipRole != "admin" || first.Status.ReadProjectRef != nil {
		t.Fatal("admin role projection")
	}
	second, err := organizationView(ref, organizationRole(source, token)[0])
	if err != nil || second.Status.MembershipRole != nil || second.Status.ReadProjectRef != nil {
		t.Fatal("role leaked to automation")
	}
	third, err := organizationView(ref, source[0])
	if err != nil || third.Status.MembershipRole == nil || *third.Status.MembershipRole != "member" || third.Status.ReadProjectRef == nil || work.ID(*third.Status.ReadProjectRef) != project {
		t.Fatal("reader role missing or shared row mutated")
	}
	if first.Metadata.ResourceVersion == second.Metadata.ResourceVersion || first.Metadata.ResourceVersion == third.Metadata.ResourceVersion {
		t.Fatal("role change reused an administrator representation")
	}
}
