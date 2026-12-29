package rest

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

const oidcCookieName = "__Host-codename-oidc"

func oidcBrowser(ctx context.Context) (string, error) {
	req, ok := ctx.Value(loginRequestKey{}).(loginRequest)
	if !ok || req.listener != management {
		return "", errcode.AUTH002
	}
	cookies := namedCookieValues(req.header, oidcCookieName)
	if len(cookies) != 1 || len(cookies[0]) != 43 {
		return "", errcode.AUTH001
	}
	return cookies[0], nil
}

func (s *strictServer) getOIDCStatus(ctx context.Context, _ server.GetOIDCStatusRequestObject) (server.GetOIDCStatusResponseObject, error) {
	if s.deps.Identity == nil {
		return nil, errcode.RES001
	}
	state, err := s.deps.Identity.service.OIDCStatus(ctx)
	if err != nil {
		return nil, err
	}
	return server.GetOIDCStatus200JSONResponse{Headers: server.GetOIDCStatus200ResponseHeaders{CacheControl: new("no-store")},
		Body: server.OIDCStatus{Available: state.Available && s.deps.OIDC != nil, PasswordDisabled: state.PasswordDisabled}}, nil
}

func (s *strictServer) startOIDCLogin(ctx context.Context, _ server.StartOIDCLoginRequestObject) (server.StartOIDCLoginResponseObject, error) {
	if s.deps.Identity == nil || s.deps.OIDC == nil {
		return nil, errcode.RES001
	}
	redirect, err := s.deps.Identity.service.StartOIDCLogin(ctx, s.deps.OIDC)
	if err != nil {
		return nil, err
	}
	// This is not a session. It covers the five-minute authorization window
	// and at most five more minutes of local MFA. It confers no authority.
	cookie := oidcCookieName + "=" + redirect.Browser + "; Path=/; Max-Age=600; Secure; HttpOnly; SameSite=Lax"
	return server.StartOIDCLogin200JSONResponse{Headers: server.StartOIDCLogin200ResponseHeaders{CacheControl: new("no-store"), SetCookie: &cookie},
		Body: server.OIDCRedirect{AuthorizationUrl: redirect.AuthorizationURL, Issuer: redirect.Issuer, ExpiresAt: redirect.ExpiresAt}}, nil
}

func oidcString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *strictServer) exchangeOIDCCode(ctx context.Context, req server.ExchangeOIDCCodeRequestObject) (server.ExchangeOIDCCodeResponseObject, error) {
	if s.deps.Identity == nil || s.deps.OIDC == nil {
		return nil, errcode.RES001
	}
	browser, err := oidcBrowser(ctx)
	if err != nil {
		return nil, err
	}
	code := secretString(req.Body.Code)
	defer code.Destroy()
	challenge, err := s.deps.Identity.service.ExchangeOIDCCode(ctx, s.deps.OIDC, identity.OIDCCallback{
		Code: code, State: oidcString(req.Body.State), Issuer: oidcString(req.Body.Issuer), Browser: browser,
	})
	if err != nil {
		return nil, err
	}
	token, err := revealOnce(challenge.Token)
	if err != nil {
		return nil, err
	}
	return server.ExchangeOIDCCode200JSONResponse{Headers: server.ExchangeOIDCCode200ResponseHeaders{CacheControl: new("no-store")},
		Body: server.OIDCChallenge{ChallengeToken: token, ExpiresAt: challenge.ExpiresAt, PasswordRequired: challenge.PasswordRequired}}, nil
}

func (s *strictServer) finishOIDCLogin(ctx context.Context, req server.FinishOIDCLoginRequestObject) (server.FinishOIDCLoginResponseObject, error) {
	if s.deps.Identity == nil {
		return nil, errcode.RES001
	}
	browser, err := oidcBrowser(ctx)
	if err != nil {
		return nil, err
	}
	challenge, password, totp := secretString(req.Body.ChallengeToken), secretString(req.Body.Password), secretString(req.Body.Totp)
	defer challenge.Destroy()
	defer password.Destroy()
	defer totp.Destroy()
	body, err := sessionResponse(s.deps.Identity.service.FinishOIDCLogin(ctx, browser, challenge, password, totp))
	if err != nil {
		return nil, err
	}
	body.PublicExposure = s.config.publicExposure()
	response := server.FinishLogin200JSONResponse{Body: body}
	if err := s.issueWebSession(&response); err != nil {
		return nil, err
	}
	return server.FinishOIDCLogin200JSONResponse{Body: response.Body, Headers: server.FinishOIDCLogin200ResponseHeaders{
		CacheControl: new("no-store"), SetCookie: response.Headers.SetCookie,
	}}, nil
}

func (s *strictServer) getOIDCSettings(ctx context.Context, _ server.GetOIDCSettingsRequestObject) (server.GetOIDCSettingsResponseObject, error) {
	if s.deps.Identity == nil || webSessionOrigin(ctx) == "" {
		return nil, errcode.AUTH002
	}
	v, err := s.deps.Identity.service.OIDCSettings(ctx, authSession(ctx).session)
	if err != nil {
		return nil, err
	}
	body := server.OIDCSettings{Generation: v.Generation, CurrentAccount: v.CurrentAccount, Issuer: v.Issuer, ClientId: v.ClientID,
		Available: v.Available && s.deps.OIDC != nil, Configurable: v.Configurable, Confidential: v.Confidential,
		PasswordDisabled: v.PasswordDisabled, Mappings: make([]server.OIDCMapping, len(v.Mappings))}
	if !v.LatestEmergency.IsZero() {
		body.LatestEmergencyAt = &v.LatestEmergency
	}
	if v.EmergencyAccount != "" {
		body.EmergencyAccount = &v.EmergencyAccount
	}
	for i, link := range v.Mappings {
		body.Mappings[i] = server.OIDCMapping{LinkId: server.UID(link.ID), Account: link.Account, Linked: link.Linked, Active: link.Active}
	}
	return server.GetOIDCSettings200JSONResponse{Body: body, Headers: server.GetOIDCSettings200ResponseHeaders{CacheControl: new("no-store")}}, nil
}

func (s *strictServer) configureOIDC(ctx context.Context, req server.ConfigureOIDCRequestObject) (server.ConfigureOIDCResponseObject, error) {
	if s.deps.Identity == nil || webSessionOrigin(ctx) == "" {
		return nil, errcode.AUTH002
	}
	v := req.Body.Settings
	input := identity.OIDCChange{Generation: v.Generation, Issuer: v.Issuer, ClientID: v.ClientId, Confidential: v.Confidential,
		PasswordDisabled: v.PasswordDisabled, ClientSecretSHA256: oidcString(v.ClientSecretSHA256), Mappings: make([]identity.OIDCBinding, len(v.Mappings))}
	for i, link := range v.Mappings {
		input.Mappings[i] = identity.OIDCBinding{Account: link.Account, Subject: oidcString(link.Subject)}
		if link.LinkId != nil {
			input.Mappings[i].LinkID = work.ID(*link.LinkId).String()
		}
	}
	proof := secretvalue.New([]byte(stepUpPrefix + req.Params.CodenameStepUp))
	password, secret := secretString(req.Body.Password), secretString(req.Body.ClientSecret)
	defer proof.Destroy()
	defer password.Destroy()
	defer secret.Destroy()
	if err := s.deps.Identity.service.ConfigureOIDC(ctx, authSession(ctx).session, s.deps.OIDC, input, password, secret, proof); err != nil {
		return nil, err
	}
	return server.ConfigureOIDC204Response{Headers: server.ConfigureOIDC204ResponseHeaders{
		CacheControl: new("no-store"), SetCookie: clearedSessionCookie(),
	}}, nil
}
