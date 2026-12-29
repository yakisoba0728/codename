package rest

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func cookieOnlySettings(operation string) bool {
	switch operation {
	case "listPasskeys", "startPasskeyRegistration", "finishPasskeyRegistration", "revokePasskey", "getOIDCSettings", "configureOIDC":
		return true
	default:
		return false
	}
}

func (s *strictServer) listPasskeys(ctx context.Context, _ server.ListPasskeysRequestObject) (server.ListPasskeysResponseObject, error) {
	if s.deps.Identity == nil {
		return nil, errcode.RES001
	}
	keys, err := s.deps.Identity.service.ListPasskeys(ctx, authSession(ctx).session, webSessionOrigin(ctx))
	if err != nil {
		return nil, err
	}
	result := server.PasskeyList{Items: make([]server.PasskeyInfo, len(keys))}
	for i, key := range keys {
		result.Items[i] = server.PasskeyInfo{PasskeyId: server.UID(key.ID), Label: key.Label, CreatedAt: key.CreatedAt}
		if !key.LastUsedAt.IsZero() {
			result.Items[i].LastUsedAt = &key.LastUsedAt
		}
	}
	return server.ListPasskeys200JSONResponse{Body: result,
		Headers: server.ListPasskeys200ResponseHeaders{CacheControl: new("no-store")}}, nil
}

func (s *strictServer) startPasskeyRegistration(ctx context.Context, _ server.StartPasskeyRegistrationRequestObject) (server.StartPasskeyRegistrationResponseObject, error) {
	if s.deps.Identity == nil {
		return nil, errcode.RES001
	}
	options, err := s.deps.Identity.service.BeginPasskeyRegistration(ctx, authSession(ctx).session, webSessionOrigin(ctx))
	if err != nil {
		return nil, err
	}
	algorithms := make([]server.PasskeyRegistrationChallengeAlgorithms, len(options.Algorithms))
	for i, algorithm := range options.Algorithms {
		algorithms[i] = server.PasskeyRegistrationChallengeAlgorithms(algorithm)
	}
	return server.StartPasskeyRegistration200JSONResponse{
		Headers: server.StartPasskeyRegistration200ResponseHeaders{CacheControl: new("no-store")},
		Body: server.PasskeyRegistrationChallenge{
			RegistrationId: server.UID(options.RegistrationID), ExpiresAt: options.ExpiresAt,
			RpId: options.RPID, UserHandle: options.UserHandle, UserName: options.UserName,
			Challenge: options.Challenge, TimeoutMs: options.TimeoutMS, ExcludeCredentialIds: options.CredentialIDs,
			UserVerification: server.PasskeyRegistrationChallengeUserVerificationRequired, Algorithms: algorithms,
		},
	}, nil
}

func (s *strictServer) finishPasskeyRegistration(ctx context.Context, request server.FinishPasskeyRegistrationRequestObject) (server.FinishPasskeyRegistrationResponseObject, error) {
	if s.deps.Identity == nil {
		return nil, errcode.RES001
	}
	body := request.Body
	if body == nil || body.ClientDataJSON == nil || body.AttestationObject == nil {
		return nil, errcode.REQ006
	}
	proof := secretvalue.New([]byte(stepUpPrefix + request.Params.CodenameStepUp))
	defer proof.Destroy()
	input := identity.PasskeyRegistration{RegistrationID: work.ID(body.RegistrationId), Label: body.Label,
		CredentialID: body.CredentialId, ClientDataJSON: *body.ClientDataJSON, AttestationObject: *body.AttestationObject}
	err := s.deps.Identity.service.FinishPasskeyRegistration(ctx, authSession(ctx).session, webSessionOrigin(ctx), input, proof)
	if err != nil {
		return nil, err
	}
	return server.FinishPasskeyRegistration204Response{Headers: server.FinishPasskeyRegistration204ResponseHeaders{
		CacheControl: new("no-store"), SetCookie: clearedSessionCookie(),
	}}, nil
}

func (s *strictServer) revokePasskey(ctx context.Context, request server.RevokePasskeyRequestObject) (server.RevokePasskeyResponseObject, error) {
	if s.deps.Identity == nil {
		return nil, errcode.RES001
	}
	proof := secretvalue.New([]byte(stepUpPrefix + request.Params.CodenameStepUp))
	defer proof.Destroy()
	err := s.deps.Identity.service.RevokePasskey(ctx, authSession(ctx).session, webSessionOrigin(ctx), work.ID(request.Body.PasskeyId), proof)
	if err != nil {
		return nil, err
	}
	return server.RevokePasskey204Response{Headers: server.RevokePasskey204ResponseHeaders{
		CacheControl: new("no-store"), SetCookie: clearedSessionCookie(),
	}}, nil
}

func (h *IdentityHandlers) beginStepUp(ctx context.Context, intent ports.ActionIntent, method *server.StepUpIntentMethod) (server.StepUpChallenge, error) {
	session, origin := authSession(ctx).session, webSessionOrigin(ctx)
	if cookieOnlySettings(string(intent.Action)) && origin == "" {
		return server.StepUpChallenge{}, errcode.AUTH002
	}
	if method == nil || *method == server.Totp {
		step, err := h.service.Begin(ctx, session, intent, nil)
		return server.StepUpChallenge{ChallengeId: server.UID(step.ID), ExpiresAt: step.ExpiresAt}, err
	}
	if *method != server.Passkey || origin == "" {
		return server.StepUpChallenge{}, errcode.AUTH002
	}
	step, options, err := h.service.BeginPasskeyStepUp(ctx, session, intent, origin)
	if err != nil {
		return server.StepUpChallenge{}, err
	}
	return server.StepUpChallenge{ChallengeId: server.UID(step.ID), ExpiresAt: step.ExpiresAt,
		Passkey: &server.PasskeyRequestOptions{RpId: options.RPID, Challenge: options.Challenge,
			TimeoutMs: options.TimeoutMS, AllowCredentialIds: options.CredentialIDs,
			UserVerification: server.PasskeyRequestOptionsUserVerificationRequired}}, nil
}

func (h *IdentityHandlers) verifyStepUp(ctx context.Context, session ports.HumanSession, body server.StepUpProofInput) (ports.StepUpToken, error) {
	id := model.ChallengeID(body.ChallengeId)
	if body.Passkey == nil && body.Totp != nil {
		evidence := secretString(body.Totp)
		defer evidence.Destroy()
		return h.service.Verify(ctx, session, id, evidence)
	}
	key := body.Passkey
	if body.Totp != nil || key == nil || key.ClientDataJSON == nil || key.AuthenticatorData == nil || key.Signature == nil {
		return ports.StepUpToken{}, errcode.REQ006
	}
	assertion := identity.PasskeyAssertion{CredentialID: key.CredentialId, ClientDataJSON: *key.ClientDataJSON,
		AuthenticatorData: *key.AuthenticatorData, Signature: *key.Signature}
	if key.UserHandle != nil {
		assertion.UserHandle = *key.UserHandle
	}
	return h.service.VerifyPasskeyStepUp(ctx, session, id, webSessionOrigin(ctx), assertion)
}
