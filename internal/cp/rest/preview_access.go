package rest

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// The API requests a signature by reference and verifies the exact signed
// evidence independently before returning a credential once.
type PreviewAccess struct {
	Scope previewaccess.Scope
	Key   ed25519.PublicKey
	Sign  func(context.Context, work.ID, work.ID) (string, error)
}

func previewOperation(action string) bool {
	switch action {
	case "getPreviewAccess", "openPreview", "sharePreview", "revokePreview":
		return true
	}
	return false
}

func (s *strictServer) allowPreviewRequest(r *http.Request) bool {
	cfg := s.deps.PreviewAccess
	if cfg == nil || !cfg.Scope.Valid() || cfg.Sign == nil || len(cfg.Key) != ed25519.PublicKeySize ||
		cfg.Scope.Installation != s.deps.HierarchyInstallation || s.deps.RequestAudit == nil || s.deps.Identity == nil ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		return false
	}
	origin, err := middleware.ManagementOrigin(s.config.ManagementOrigin)
	if err != nil || origin.Check(r) != nil {
		return false
	}
	u, err := url.Parse(s.config.ManagementOrigin)
	if err != nil || u.Scheme != "https" || u.Hostname() == cfg.Scope.Zone || strings.HasSuffix(u.Hostname(), "."+cfg.Scope.Zone) {
		return false
	}
	_, peer := requestPeer(r)
	switch s.config.TLSTermination {
	case "local":
		return peer.IsValid() && r.TLS != nil
	case "edge", "tailscale":
		return peer.IsLoopback()
	}
	return false
}

func (s *strictServer) previewDirectory(ctx context.Context, org, project, group server.UID) (ports.PreviewDirectory, ports.PreviewAccessQuery, error) {
	var q ports.PreviewAccessQuery
	cfg := s.deps.PreviewAccess
	if cfg == nil || s.deps.Identity == nil || Principal(ctx).Kind() != model.SubjectHuman || cfg.Scope.Organization != work.ID(org) ||
		cfg.Scope.Group != work.ID(group) || work.ID(project) == (work.ID{}) {
		return nil, q, errcode.RES001
	}
	directory, ok := s.deps.Identity.backend.(ports.PreviewDirectory)
	if !ok {
		return nil, q, errcode.RES001
	}
	scope, err := tenantScope(Principal(ctx), s.hierarchyRef(org, server.UID{}, server.UID{}))
	q = ports.PreviewAccessQuery{Scope: scope, Edge: cfg.Scope, Project: work.ID(project)}
	return directory, q, err
}

func (s *strictServer) getPreviewAccess(ctx context.Context, req server.GetPreviewAccessRequestObject) (server.GetPreviewAccessResponseObject, error) {
	directory, q, err := s.previewDirectory(ctx, req.OrgId, req.ProjectId, req.PreviewGroupId)
	if err != nil {
		return nil, err
	}
	status, err := directory.PreviewAccess(ctx, q)
	if err != nil {
		return nil, err
	}
	out := server.GetPreviewAccess200JSONResponse{GroupRef: req.PreviewGroupId, ProjectRef: req.ProjectId, CanShare: status.CanShare, Zone: q.Edge.Zone,
		Targets: make([]server.PreviewAccessTarget, 0, len(status.Targets))}
	for _, target := range status.Targets {
		c := target.Candidate
		if !c.Valid(q.Edge.Zone) || c.Project != q.Project {
			return nil, errcode.RES001
		}
		row := server.PreviewAccessTarget{ApplicationRef: server.UID(c.Application), EnvironmentRef: server.UID(c.Environment), Number: c.Number, Generation: c.Generation,
			HeadSha: c.Head, Host: c.Host, ExpiresAt: time.UnixMicro(c.Expires).UTC(), Links: []server.PreviewAccessLink{}}
		if status.CanShare {
			for _, link := range target.Links {
				row.Links = append(row.Links, server.PreviewAccessLink{Id: server.UID(link.ID), ExpiresAt: link.Expires.UTC()})
			}
		}
		out.Targets = append(out.Targets, row)
	}
	return out, nil
}

type previewAction struct {
	org, project, group server.UID
	name                model.Action
	body                any
	proof               string
	input               ports.PreviewAccessChange
}

func (s *strictServer) changePreview(ctx context.Context, a previewAction) (ports.PreviewAccessDecision, string, error) {
	var empty ports.PreviewAccessDecision
	directory, q, err := s.previewDirectory(ctx, a.org, a.project, a.group)
	if err != nil {
		return empty, "", err
	}
	if a.input.IdempotencyKey == "" || a.name != "openPreview" && a.proof == "" {
		return empty, "", errcode.REQ006
	}
	// The closed request schemas contain only integers, a lowercase SHA and
	// an optional canonical UUID, in the generated lexical field order.
	data, err := json.Marshal(a.body)
	if err != nil {
		return empty, "", errcode.REQ006
	}
	a.input.PreviewAccessQuery = q
	a.input.Intent = ports.ActionIntent{Action: a.name, Digest: sha256.Sum256(data), Resource: ports.ScopedResource{
		Scope: s.hierarchyRef(a.org, a.project, server.UID{}), Resource: work.ResourceRef{ID: q.Edge.Group}}}
	var verify func(context.Context, ports.TenantTx) error
	if a.name != "openPreview" {
		token := secretvalue.New([]byte(stepUpPrefix + a.proof))
		defer token.Destroy()
		verify = func(ctx context.Context, tx ports.TenantTx) error {
			_, err := s.deps.Identity.service.ConsumeInTx(ctx, tx, authSession(ctx).session, a.input.Intent, token)
			return err
		}
	}
	result, err := directory.ChangePreviewAccess(ctx, a.input, verify)
	if err != nil {
		return empty, "", err
	}
	if a.name == "revokePreview" {
		// Revocation has already committed. A lost notification must not
		// undo it. The previous file expires no later than one minute.
		notify, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, _ = s.deps.PreviewAccess.Sign(notify, q.Edge.Organization, result.Ticket.ID)
		return result, "", nil
	}
	signed, err := s.deps.PreviewAccess.Sign(ctx, q.Edge.Organization, result.Ticket.ID)
	ticket, check := previewaccess.VerifyTicket(signed, s.deps.PreviewAccess.Key, time.Now())
	if err != nil || check != nil || ticket != result.Ticket || ticket.Scope != q.Edge || ticket.Candidate.Project != q.Project {
		cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := directory.WithdrawUnissuedPreview(cancelCtx, q, result.Ticket.ID); err != nil {
			return empty, "", errcode.PLATFORM001
		}
		return empty, "", errcode.RUN002
	}
	return result, signed, nil
}

func (s *strictServer) issuePreview(ctx context.Context, a previewAction) (server.IssuedPreviewAccess, error) {
	out, code, err := s.changePreview(ctx, a)
	if err != nil {
		return server.IssuedPreviewAccess{}, err
	}
	t := out.Ticket
	return server.IssuedPreviewAccess{Id: server.UID(t.ID), GroupRef: a.group, ProjectRef: a.project, EnvironmentRef: server.UID(t.Candidate.Environment),
		Generation: t.Candidate.Generation, HeadSha: t.Candidate.Head, Number: t.Candidate.Number, Host: t.Candidate.Host,
		ExchangeBefore: time.UnixMicro(t.ExchangeBefore).UTC(), ExpiresAt: time.UnixMicro(t.Expires).UTC(), Token: code}, nil
}

func (s *strictServer) openPreview(ctx context.Context, r server.OpenPreviewRequestObject) (server.OpenPreviewResponseObject, error) {
	if r.Body == nil {
		return nil, errcode.REQ006
	}
	issued, err := s.issuePreview(ctx, previewAction{org: r.OrgId, project: r.ProjectId, group: r.PreviewGroupId, name: "openPreview", body: r.Body,
		input: ports.PreviewAccessChange{IdempotencyKey: r.Params.IdempotencyKey, Number: r.Body.Number, Generation: r.Body.Generation, Head: r.Body.HeadSha}})
	return server.OpenPreview200JSONResponse(issued), err
}
func (s *strictServer) sharePreview(ctx context.Context, r server.SharePreviewRequestObject) (server.SharePreviewResponseObject, error) {
	if r.Body == nil || r.Body.TtlSeconds < 1 || r.Body.TtlSeconds > int(previewaccess.ShareTTL/time.Second) {
		return nil, errcode.REQ006
	}
	issued, err := s.issuePreview(ctx, previewAction{org: r.OrgId, project: r.ProjectId, group: r.PreviewGroupId, name: "sharePreview", body: r.Body, proof: r.Params.CodenameStepUp,
		input: ports.PreviewAccessChange{IdempotencyKey: r.Params.IdempotencyKey, Number: r.Body.Number, Generation: r.Body.Generation, Head: r.Body.HeadSha, TTL: time.Duration(r.Body.TtlSeconds) * time.Second}})
	return server.SharePreview200JSONResponse(issued), err
}
func (s *strictServer) revokePreview(ctx context.Context, r server.RevokePreviewRequestObject) (server.RevokePreviewResponseObject, error) {
	if r.Body == nil {
		return nil, errcode.REQ006
	}
	result, _, err := s.changePreview(ctx, previewAction{org: r.OrgId, project: r.ProjectId, group: r.PreviewGroupId, name: "revokePreview", body: r.Body, proof: r.Params.CodenameStepUp,
		input: ports.PreviewAccessChange{IdempotencyKey: r.Params.IdempotencyKey, Number: r.Body.Number, Generation: r.Body.Generation, Head: r.Body.HeadSha, Link: work.ID(r.Body.LinkRef)}})
	if err != nil {
		return nil, err
	}
	return server.RevokePreview200JSONResponse{Id: server.UID(result.Ticket.ID), RevokedAt: result.RevokedAt.UTC()}, nil
}
