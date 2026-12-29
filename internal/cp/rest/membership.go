package rest

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func (s *strictServer) membershipDirectory(ctx context.Context, org server.UID) (ports.MembershipDirectory, model.TenantScope, error) {
	if s.deps.Identity == nil || Principal(ctx).Kind() != model.SubjectHuman {
		return nil, model.TenantScope{}, errcode.AUTH002
	}
	directory, ok := s.deps.Identity.backend.(ports.MembershipDirectory)
	if !ok {
		return nil, model.TenantScope{}, errcode.PLATFORM001
	}
	scope, err := tenantScope(Principal(ctx), s.hierarchyRef(org, server.UID{}, server.UID{}))
	return directory, scope, err
}

func memberView(row ports.Member) server.Membership {
	m := server.Membership{UserRef: server.UID(row.User), Role: server.MembershipRole(row.Role), Generation: 1}
	if row.Role == "member" {
		m.ProjectRef = new(server.UID(row.Project))
		m.Access = new(server.MembershipAccess("read"))
	}
	if !row.RevokedAt.IsZero() {
		m.Generation = 2
		m.RevokedAt = &row.RevokedAt
	}
	return m
}

func invitationView(row ports.MemberInvitation) server.MemberInvitation {
	invitation := server.MemberInvitation{Id: server.UID(row.ID), UserRef: server.UID(row.User), ProjectRef: server.UID(row.Project),
		CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, Phase: server.MemberInvitationPhase(row.Phase), Role: "member", Access: "read", Generation: 1}
	if row.Phase != "Pending" {
		invitation.Generation = 2
	}
	return invitation
}

func membershipPage[Row, View any](ctx context.Context, s *strictServer, org server.UID, action string, size *int, token *string,
	list func(ports.MembershipDirectory, context.Context, model.TenantScope, work.ID, int32) ([]Row, error),
	id func(Row) work.ID, view func(Row) View) ([]View, *string, error) {
	directory, scope, err := s.membershipDirectory(ctx, org)
	if err != nil {
		return nil, nil, err
	}
	page, err := s.page(ctx, action, scope.Ref(), size, token)
	if err != nil {
		return nil, nil, err
	}
	rows, err := list(directory, ctx, scope, page.after.ID, page.limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *string
	if len(rows) > int(page.limit) {
		rows = rows[:page.limit]
		next = s.nextPage(page, pagePosition{ID: id(rows[page.limit-1])})
	}
	items := make([]View, len(rows))
	for i, row := range rows {
		items[i] = view(row)
	}
	return items, next, nil
}

func (s *strictServer) listMember(ctx context.Context, req server.ListMemberRequestObject) (server.ListMemberResponseObject, error) {
	rows, next, err := membershipPage(ctx, s, req.OrgId, "listMember", req.Params.PageSize, req.Params.PageToken,
		ports.MembershipDirectory.Members, func(m ports.Member) work.ID { return m.User }, memberView)
	return server.ListMember200JSONResponse{Items: rows, NextPageToken: next}, err
}

func (s *strictServer) listMemberInvitation(ctx context.Context, req server.ListMemberInvitationRequestObject) (server.ListMemberInvitationResponseObject, error) {
	rows, next, err := membershipPage(ctx, s, req.OrgId, "listMemberInvitation", req.Params.PageSize, req.Params.PageToken,
		ports.MembershipDirectory.Invitations, func(v ports.MemberInvitation) work.ID { return v.ID }, invitationView)
	return server.ListMemberInvitation200JSONResponse{Items: rows, NextPageToken: next}, err
}

func (s *strictServer) changeMembership(ctx context.Context, org server.UID, action model.Action, body any, proof string, c ports.MembershipChange) (ports.MembershipDecision, error) {
	directory, scope, err := s.membershipDirectory(ctx, org)
	if err != nil {
		return ports.MembershipDecision{}, err
	}
	if c.BaseGeneration < 1 || c.IdempotencyKey == "" || proof == "" {
		return ports.MembershipDecision{}, errcode.REQ006
	}
	// These generated closed objects have lexically sorted ASCII keys and
	// values restricted to UUIDs, integers, fixed enums and the opaque code.
	data, err := json.Marshal(body)
	if err != nil {
		return ports.MembershipDecision{}, err
	}
	defer clear(data)
	target := c.Invitation
	if action == "createMemberInvitation" || action == "revokeMember" {
		target = c.User
	}
	c.Scope = scope
	c.Intent = ports.ActionIntent{Action: action, Digest: sha256.Sum256(data), Resource: ports.ScopedResource{
		Scope: scope.Ref(), Resource: work.ResourceRef{ID: target},
	}}
	token := secretvalue.New([]byte(stepUpPrefix + proof))
	defer token.Destroy()
	return directory.ChangeMembership(ctx, c, func(ctx context.Context, tx ports.TenantTx) error {
		_, err := s.deps.Identity.service.ConsumeInTx(ctx, tx, authSession(ctx).session, c.Intent, token)
		return err
	})
}

func (s *strictServer) createMemberInvitation(ctx context.Context, req server.CreateMemberInvitationRequestObject) (server.CreateMemberInvitationResponseObject, error) {
	if req.Body == nil || req.Body.Role != "member" || req.Body.Access != "read" || s.deps.Identity == nil {
		return nil, errcode.REQ006
	}
	user, project := work.ID(req.Body.UserRef), work.ID(req.Body.ProjectRef)
	id, token, mac, err := s.deps.Identity.service.IssueMemberInvitation(work.ID(req.OrgId), user, project)
	if err != nil {
		return nil, err
	}
	defer token.Destroy()
	result, err := s.changeMembership(ctx, req.OrgId, "createMemberInvitation", req.Body, req.Params.CodenameStepUp, ports.MembershipChange{
		User: user, Project: project, Invitation: id, TokenMAC: mac, BaseGeneration: req.Body.BaseGeneration, IdempotencyKey: req.Params.IdempotencyKey,
	})
	if err != nil {
		return nil, err
	}
	value, err := revealOnce(token)
	if err != nil {
		return nil, err
	}
	return server.CreateMemberInvitation200JSONResponse{Invitation: invitationView(result.Invitation), Token: value}, nil
}

func (s *strictServer) acceptMemberInvitation(ctx context.Context, req server.AcceptMemberInvitationRequestObject) (server.AcceptMemberInvitationResponseObject, error) {
	if req.Body == nil || req.Body.Token == nil || s.deps.Identity == nil {
		return nil, errcode.REQ006
	}
	project, invitation, user := work.ID(req.Body.ProjectRef), work.ID(req.InvitationId), work.ID(Principal(ctx).ID())
	token := secretString(req.Body.Token)
	defer token.Destroy()
	mac, err := s.deps.Identity.service.MemberInvitationMAC(work.ID(req.OrgId), invitation, user, project, token)
	if err != nil {
		return nil, err
	}
	result, err := s.changeMembership(ctx, req.OrgId, "acceptMemberInvitation", req.Body, req.Params.CodenameStepUp, ports.MembershipChange{
		User: user, Project: project, Invitation: invitation, TokenMAC: mac, BaseGeneration: req.Body.BaseGeneration, IdempotencyKey: req.Params.IdempotencyKey,
	})
	if err != nil {
		return nil, err
	}
	return server.AcceptMemberInvitation200JSONResponse(memberView(result.Member)), nil
}

func (s *strictServer) revokeMemberInvitation(ctx context.Context, req server.RevokeMemberInvitationRequestObject) (server.RevokeMemberInvitationResponseObject, error) {
	if req.Body == nil {
		return nil, errcode.REQ006
	}
	result, err := s.changeMembership(ctx, req.OrgId, "revokeMemberInvitation", req.Body, req.Params.CodenameStepUp, ports.MembershipChange{
		Invitation: work.ID(req.InvitationId), BaseGeneration: int64(req.Body.BaseGeneration), IdempotencyKey: req.Params.IdempotencyKey,
	})
	if err != nil {
		return nil, err
	}
	return server.RevokeMemberInvitation200JSONResponse(invitationView(result.Invitation)), nil
}

func (s *strictServer) revokeMember(ctx context.Context, req server.RevokeMemberRequestObject) (server.RevokeMemberResponseObject, error) {
	if req.Body == nil {
		return nil, errcode.REQ006
	}
	if work.ID(req.UserId) == work.ID(Principal(ctx).ID()) {
		return nil, errcode.AUTH002
	}
	result, err := s.changeMembership(ctx, req.OrgId, "revokeMember", req.Body, req.Params.CodenameStepUp, ports.MembershipChange{
		User: work.ID(req.UserId), BaseGeneration: int64(req.Body.BaseGeneration), IdempotencyKey: req.Params.IdempotencyKey,
	})
	if err != nil {
		return nil, err
	}
	return server.RevokeMember200JSONResponse(memberView(result.Member)), nil
}
