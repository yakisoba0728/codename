package rest

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type Authorization struct {
	Operation      string
	Policy         string
	OrganizationID string
	Bearer         secretvalue.Value
}

type principalKey struct{}
type setupKey struct{}
type operationBearerKey struct{}
type peerAddressKey struct{}

func Principal(ctx context.Context) ports.Principal {
	principal, _ := ctx.Value(principalKey{}).(ports.Principal)
	return principal
}

func PeerAddress(ctx context.Context) string {
	peer, _ := ctx.Value(peerAddressKey{}).(string)
	return peer
}

func setupBearer(ctx context.Context) secretvalue.Value {
	token, _ := ctx.Value(setupKey{}).(secretvalue.Value)
	return token
}

func operationBearer(ctx context.Context) secretvalue.Value {
	value, _ := ctx.Value(operationBearerKey{}).(secretvalue.Value)
	return value
}

func (s *strictServer) withPeer(ctx context.Context, listener surface, r *http.Request) context.Context {
	peer, source := requestPeer(r)
	ctx = context.WithValue(ctx, peerAddressKey{}, peer)
	if listener != management {
		return ctx
	}
	return identity.WithLoginPath(ctx, identity.LoginPath{Origin: s.config.ManagementOrigin,
		Profile: s.config.AccessProfile, Termination: s.config.TLSTermination, Peer: source})
}

func (s *strictServer) authorizeLogin(ctx context.Context, op operation, next server.StrictHandlerFunc,
	w http.ResponseWriter, r *http.Request, request any) (any, error) {
	// Only the original local login accepts a bearer response. Every
	// OIDC operation requires the same-origin management web client.
	if op.id != "finishLogin" && (op.surface != management || len(r.Header.Values("Authorization")) != 0 || s.checkWebRequest(r) != nil) {
		return nil, errcode.AUTH002
	}
	ctx = context.WithValue(ctx, loginRequestKey{}, loginRequest{listener: op.surface, header: r.Header})
	return next(ctx, w, r, request)
}

// Match the mounted operation before admitting any credentials. Preview
// exchanges also require an enabled, same-origin management endpoint.
func (s *strictServer) checkedOperation(ctx context.Context, listener surface, name string, w http.ResponseWriter, r *http.Request) (operation, bool) {
	op, ok := ctx.Value(operationKey{}).(operation)
	if !ok || op.surface != listener || op.route.Operation.OperationID != name {
		return operation{}, false
	}
	if !previewOperation(op.id) {
		return op, true
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	return op, listener == management && s.allowPreviewRequest(r)
}

func (s *strictServer) authorize(listener surface) server.StrictMiddlewareFunc {
	return func(next server.StrictHandlerFunc, name string) server.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			op, ok := s.checkedOperation(ctx, listener, name, w, r)
			if !ok {
				return nil, errcode.RES001
			}
			ctx = s.withPeer(ctx, listener, r)
			switch op.policy {
			case "login-proof":
				return s.authorizeLogin(ctx, op, next, w, r, request)
			case "credentials", "local-operator":
				return next(ctx, w, r, request)
			}

			ctx, token, err := s.operationCredential(ctx, listener, op, r)
			if err != nil {
				reason := "malformed"
				if len(r.Header.Values("Authorization")) == 0 && len(sessionCookieValues(r.Header)) == 0 {
					reason = "missing"
				}
				observeAuthFailure(ctx, err, reason)
				return nil, err
			}
			defer token.Destroy()
			if op.id == "disableAI" {
				stop, cancel := context.WithTimeout(ports.WithAIStopRequest(ctx), 8*time.Second)
				defer cancel()
				return s.authorizeBearer(stop, op, token, next, w, r, request)
			}
			return s.authorizeBearer(ctx, op, token, next, w, r, request)
		}
	}
}

func (s *strictServer) operationCredential(ctx context.Context, listener surface, op operation, r *http.Request) (context.Context, secretvalue.Value, error) {
	if call, ok := remoteInvocation(ctx); ok {
		if listener != management || !call.permits(op.id) {
			return ctx, secretvalue.Value{}, errcode.AUTH001
		}
		// Dispatch carries an already authenticated AI principal. No secret
		// or browser session is needed by the shared authorization path.
		return ctx, secretvalue.Value{}, nil
	}
	return s.requestCredential(ctx, listener, op, r)
}

func (s *strictServer) authorizeBearer(ctx context.Context, op operation, token secretvalue.Value,
	next server.StrictHandlerFunc, w http.ResponseWriter, r *http.Request, request any) (any, error) {
	if isHierarchyOperation(op.id, op.policy) {
		return s.authorizeHierarchy(ctx, op, token, next, w, r, request)
	}
	switch op.policy {
	case "local-setup":
		return next(context.WithValue(ctx, setupKey{}, token), w, r, request)
	case "operations:read":
		return next(context.WithValue(ctx, operationBearerKey{}, token), w, r, request)
	}
	auth := Authorization{op.id, op.policy, chi.URLParam(r, "orgId"), token}
	ctx, principal, err := s.authorizePrincipal(ctx, auth)
	if err != nil {
		return nil, err
	}
	if (auth.Operation == string(model.PlanAgentRevoke) || model.CheckpointRevocationPlan(model.Action(auth.Operation))) && principal.Kind() != model.SubjectHuman {
		return nil, errcode.AUTH002
	}
	response, err := next(context.WithValue(ctx, principalKey{}, principal), w, r, request)
	if auth.OrganizationID != "" || isPlanPolicy(auth.Policy) || isBackupConfiguration(auth.Operation) {
		err = hideDenied(err)
	}
	return response, err
}

func (s *strictServer) authorizeHierarchy(ctx context.Context, op operation, token secretvalue.Value,
	next server.StrictHandlerFunc, w http.ResponseWriter, r *http.Request, request any) (any, error) {
	ctx, credential, err := s.deps.Identity.authenticateCredential(ctx, Authorization{
		Operation: op.id, Policy: op.policy, OrganizationID: chi.URLParam(r, "orgId"), Bearer: token,
	})
	if err != nil {
		return nil, hideDenied(err)
	}
	if strings.HasPrefix(op.policy, "human-") && credential.Principal.Kind() != model.SubjectHuman {
		return nil, errcode.RES001
	}
	ctx = context.WithValue(ctx, hierarchyCredentialKey{}, credential)
	if isStreamOperation(op.id) {
		ctx = context.WithValue(ctx, streamRequestKey{}, r)
	}
	response, err := next(context.WithValue(ctx, principalKey{}, credential.Principal), w, r, request)
	return response, hideDenied(err)
}

func (s *strictServer) authorizePrincipal(ctx context.Context, auth Authorization) (context.Context, ports.Principal, error) {
	if s.deps.Identity != nil {
		if edgeOperation(auth.Operation) || specOperation(auth.Operation) || plans.EdgeConfiguration(model.Action(auth.Operation)) || isSupplyOperation(auth.Operation) || isBackupConfiguration(auth.Operation) || isBackupRead(auth.Operation) || isReleasePolicy(auth.Policy) || isPlanPolicy(auth.Policy) || auth.Policy == "inventory:read" || model.FleetPlan(model.Action(auth.Operation)) {
			ctx, credential, err := s.deps.Identity.authenticateCredential(ctx, auth)
			switch auth.Operation {
			case "verifyCluster", "verifyRoute", "verifyProviderAccount":
				if err == nil && credential.Principal.Kind() == model.SubjectAutomation &&
					credential.Scope.OrganizationID.String() != auth.OrganizationID {
					err = errcode.RES001
				}
			}
			return ctx, credential.Principal, hideDenied(err)
		}
		ctx, credential, err := s.deps.Identity.authenticateCredential(ctx, auth)
		if err == nil && credential.Principal.Kind() != model.SubjectHuman {
			err = errcode.AUTH001
		}
		return ctx, credential.Principal, hideDenied(err)
	}
	principal, err := s.deps.Authorize(ctx, auth)
	if err != nil {
		return ctx, ports.Principal{}, hideDenied(err)
	}
	if !principal.Valid() || principal.Kind() != model.SubjectHuman {
		return ctx, ports.Principal{}, errcode.AUTH001
	}
	observeCredential(ctx, principal, work.ID{})
	return ctx, principal, nil
}

func hideDenied(err error) error {
	if errcode.Of(err) == errcode.AUTH002 {
		return errcode.RES001
	}
	return err
}

func bearer(header http.Header) (secretvalue.Value, error) {
	values := header.Values("Authorization")
	if len(values) != 1 {
		return secretvalue.Value{}, errcode.AUTH001
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" ||
		strings.ContainsAny(token, " ,\t") {
		return secretvalue.Value{}, errcode.AUTH001
	}
	return secretvalue.New([]byte(token)), nil
}

func isReleasePolicy(policy string) bool {
	return policy == "releases:read" || policy == "releases:write"
}

func isPlanPolicy(policy string) bool {
	return policy == "plan-original:read" || policy == "plan-original:apply"
}

func isApprovalOperation(action string) bool {
	switch action {
	case "listApproval", "getApproval", "approveApproval", "approveApprovalBatch", "denyApproval", "planResolveHeldOperation", "planAdoptOperationTransition":
		return true
	default:
		return false
	}
}
