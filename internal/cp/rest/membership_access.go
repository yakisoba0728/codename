package rest

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/policy"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func membershipAction(action model.Action) bool {
	switch string(action) {
	case "createMemberInvitation", "acceptMemberInvitation", "revokeMemberInvitation", "revokeMember":
		return true
	default:
		return false
	}
}

func (h *IdentityHandlers) recipient(ctx context.Context, org, invitation work.ID, principal ports.Principal) error {
	directory, ok := h.backend.(ports.MembershipDirectory)
	if !ok {
		return errcode.AUTH002
	}
	scope, err := tenantScope(principal, model.ScopeRef{InstallationID: h.operator.InstallationID(), OrganizationID: org})
	if err != nil {
		return err
	}
	return directory.InvitationRecipient(ctx, scope, invitation)
}

// Only the pending recipient may request an acceptance proof, before a
// membership exists. No other step-up receives this exception.
func (h *IdentityHandlers) authorizeMembershipIntent(ctx context.Context, principal ports.Principal, body server.StepUpIntent) error {
	org, target := uidValue(body.OrgRef), uidValue(body.TargetRef)
	if principal.Kind() != model.SubjectHuman || org == (work.ID{}) || target == (work.ID{}) ||
		body.ProjectRef != nil || body.EnvironmentRef != nil || body.ApprovalBatch != nil {
		return errcode.AUTH002
	}
	if body.Operation == "acceptMemberInvitation" {
		return h.recipient(ctx, org, target, principal)
	}
	return h.backend.AuthorizeOrganization(ctx, org, principal.ID())
}

func (h *IdentityHandlers) authorizeOrganizationAction(ctx context.Context, org work.ID, principal ports.Principal, action model.Action) error {
	if action == "acceptMemberInvitation" {
		return h.recipient(ctx, org, work.ID{}, principal)
	}
	err := h.backend.AuthorizeOrganization(ctx, org, principal.ID())
	if err == nil || errcode.Of(err) != errcode.AUTH002 ||
		policy.ProjectReaderKind(action) == "" && action != "getPreviewAccess" && action != "openPreview" {
		return err
	}
	reader, ok := h.backend.(ports.ProjectReader)
	if !ok {
		return err
	}
	scope, err := tenantScope(principal, model.ScopeRef{InstallationID: h.operator.InstallationID(), OrganizationID: org})
	if err != nil {
		return err
	}
	return reader.HasReaderGrant(ctx, scope)
}

// Keep MemberOrganizations admin-only for event streams and every other
// consumer. Only listOrg can add project-reader organizations.
func (s *strictServer) visibleOrganizations(ctx context.Context) ([]work.ID, error) {
	orgs, err := s.memberOrganizations(ctx)
	principal := hierarchyCredential(ctx).Principal
	if err != nil || principal.Kind() != model.SubjectHuman || s.deps.Identity == nil {
		return orgs, err
	}
	reader, ok := s.deps.Identity.backend.(ports.ProjectReader)
	if !ok {
		return orgs, nil
	}
	additional, err := reader.ReaderOrganizations(ctx, principal)
	if err != nil {
		return nil, err
	}
	return append(orgs, additional...), nil
}

func (s *strictServer) readAuthorizedHierarchy(ctx context.Context, action model.Action, input ports.HierarchyQuery) ([]ports.HierarchyRecord, error) {
	ref := input.Scope
	switch input.Kind {
	case "Project":
		ref.ProjectID = input.ID
	case "Environment":
		ref.EnvironmentID = input.ID
	}
	err := s.authorizeRead(ctx, action, ref, applicationResource(input))
	principal := hierarchyCredential(ctx).Principal
	if err == nil {
		rows, err := s.deps.Hierarchy.ReadHierarchy(ctx, input)
		if err == nil && input.Kind == "Organization" {
			rows = organizationRole(rows, principal)
		}
		return rows, err
	}
	if principal.Kind() != model.SubjectHuman || errcode.Of(err) != errcode.AUTH002 || policy.ProjectReaderKind(action) == "" {
		return nil, err
	}
	reader, ok := s.deps.Identity.backend.(ports.ProjectReader)
	if !ok {
		return nil, err
	}
	return reader.ReadMemberHierarchy(ctx, principal, action, input)
}

// The generic human hierarchy path requires a current administrator. An
// automation credential never inherits role UI metadata from its issuer.
func organizationRole(rows []ports.HierarchyRecord, principal ports.Principal) []ports.HierarchyRecord {
	result := make([]ports.HierarchyRecord, len(rows))
	copy(result, rows)
	for i := range result {
		result[i].MembershipRole, result[i].ReadProject = "", work.ID{}
		if principal.Kind() == model.SubjectHuman {
			result[i].MembershipRole = "admin"
		}
	}
	return result
}
