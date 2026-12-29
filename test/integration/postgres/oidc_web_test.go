//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/cp/bootstrap"
	"github.com/codename-dev/codename/internal/cp/rest"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/requestproof"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/testkit/oidc"
	"github.com/codename-dev/codename/internal/transport/egress/oidclogin"
)

// Run the strict management API on a loopback test socket. The synthetic
// provider never leaves the process, including discovery and JWKS requests.
type oidcHTTP struct {
	origin              string
	cookie, csrf, proof string
	client              *http.Client
}

func newOIDCHTTP(t *testing.T, l *passkeyLab, provider *oidc.Provider) *oidcHTTP {
	t.Helper()
	principal, err := model.NewSubject(model.SubjectID(l.installation), model.SubjectHuman)
	require(t, err)
	operator, err := model.NewInstallAction(l.installation, principal, model.InstallBootstrap)
	require(t, err)
	deps := bootstrap.IdentityAPIDependencies(l.service, l.store, operator)
	deps.OIDC = oidclogin.New(provider)
	routers, err := rest.New(l.ctx, rest.Config{ManagementOrigin: passkeyOrigin, AccessProfile: "local", TLSTermination: "local", IsolationProfile: "standard",
		ListenAddress: "127.0.0.1", ListenPort: 7400}, deps)
	require(t, err)
	local, err := net.Listen("unix", filepath.Join(t.TempDir(), "local"))
	require(t, err)
	management, err := net.Listen("tcp", "127.0.0.1:0")
	require(t, err)
	ctx, cancel := context.WithCancel(l.ctx)
	done := make(chan error, 1)
	go func() { done <- routers.Serve(ctx, management, local, nil) }()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() { client.CloseIdleConnections(); cancel(); require(t, <-done) })
	return &oidcHTTP{origin: "http://" + management.Addr().String(), client: client}
}

func (h *oidcHTTP) call(t *testing.T, path string, input any, want int, result any) string {
	t.Helper()
	method := "GET"
	var reader io.Reader
	if input != nil {
		method = "POST"
		raw, err := json.Marshal(input)
		require(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, h.origin+"/api/v1/auth/"+path, reader)
	require(t, err)
	req.Host = strings.TrimPrefix(passkeyOrigin, "https://")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Codename-Client", "web")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", passkeyOrigin)
	}
	if h.cookie != "" {
		req.Header.Set("Cookie", h.cookie)
	}
	if h.csrf != "" {
		req.Header.Set("X-CSRF-Token", h.csrf)
	}
	if h.proof != "" {
		req.Header.Set("Codename-Step-Up", h.proof)
	}
	resp, err := h.client.Do(req)
	require(t, err)
	defer func() { require(t, resp.Body.Close()) }()
	if resp.StatusCode != want {
		var problem struct{ Code string }
		_ = json.NewDecoder(resp.Body).Decode(&problem)
		t.Fatalf("%s %s returned %d (%s), expected %d", method, path, resp.StatusCode, problem.Code, want)
	}
	if want < 300 && resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("cacheable identity response")
	}
	if result != nil {
		require(t, json.NewDecoder(resp.Body).Decode(result))
	}
	return resp.Header.Get("Set-Cookie")
}

func oidcText(t *testing.T, v secretvalue.Value) string {
	t.Helper()
	var text string
	require(t, v.Reveal(func(raw []byte) error { text = string(raw); return nil }))
	return text
}

func TestOIDCWeb(t *testing.T) {
	l := newPasskeyLab(t)
	fixture := oidc.New(t, "")
	h := newOIDCHTTP(t, l, fixture)
	owner := l.login(t, true)
	cookie, err := l.service.WebSessionCookie(owner.Token, passkeyOrigin)
	require(t, err)
	h.cookie = "__Host-codename-session=" + cookie
	h.csrf, err = l.service.WebCSRFToken(owner.Token, passkeyOrigin)
	require(t, err)
	var before server.OIDCSettings
	h.call(t, "oidc/settings", nil, 200, &before)
	if !before.Configurable || before.CurrentAccount != apiAccount {
		t.Fatal("admin settings unavailable")
	}
	settings := identity.OIDCChange{Generation: before.Generation, Issuer: oidc.Issuer, ClientID: oidc.ClientID, Mappings: []identity.OIDCBinding{{Account: apiAccount, Subject: oidc.Subject}}}
	raw, err := json.Marshal(settings)
	require(t, err)
	digest, err := requestproof.Digest(raw)
	require(t, err)
	var step server.StepUpChallenge
	h.call(t, "step-up/challenge", map[string]string{"operation": "configureOIDC", "targetRef": work.ID(owner.Session.Subject).String(),
		"requestDigest": "sha256:" + digest.String()}, 200, &step)
	var proof server.StepUpProofIssued
	h.call(t, "step-up/verify", map[string]any{"challengeId": step.ChallengeId, "totp": oidcText(t, l.code(t))}, 200, &proof)
	h.proof = proof.Proof
	header := h.call(t, "oidc/settings", map[string]any{"settings": settings, "password": oidcText(t, l.password)}, 204, nil)
	if !strings.Contains(header, "Max-Age=0") {
		t.Fatal("old cookie not cleared")
	}
	h.csrf, h.proof = "", ""
	h.call(t, "session", nil, 401, nil)
	h.cookie = ""
	var status server.OIDCStatus
	h.call(t, "oidc", nil, 200, &status)
	if !status.Available {
		t.Fatal("OIDC not available after configuration")
	}
	var start server.OIDCRedirect
	header = h.call(t, "oidc/start", struct{}{}, 200, &start)
	if !strings.HasPrefix(header, "__Host-codename-oidc=") || !strings.Contains(header, "Secure; HttpOnly; SameSite=Lax") {
		t.Fatal("unsafe OIDC cookie")
	}
	binding, _, _ := strings.Cut(header, ";")
	state, code := fixture.Authorize(t, start.AuthorizationUrl, passkeyOrigin+"/")
	callback := map[string]string{"state": state, "code": code, "issuer": oidc.Issuer}
	h.call(t, "oidc/callback", callback, 401, nil)
	h.cookie = binding
	var challenge server.OIDCChallenge
	h.call(t, "oidc/callback", callback, 200, &challenge)
	if !challenge.PasswordRequired || challenge.ChallengeToken == "" {
		t.Fatal("initial mapping skipped password")
	}
	h.call(t, "oidc/callback", callback, 401, nil)
	var issued server.SessionIssued
	header = h.call(t, "oidc/verify", map[string]string{"challengeToken": challenge.ChallengeToken, "password": oidcText(t, l.password), "totp": oidcText(t, l.code(t))}, 200, &issued)
	if issued.SessionToken != nil || issued.CsrfToken == nil || !strings.HasPrefix(header, "__Host-codename-session=") || !strings.Contains(header, "Secure; HttpOnly; SameSite=Strict") {
		t.Fatal("expected cookie-only web session")
	}
	h.cookie, _, _ = strings.Cut(header, ";")
	var after server.OIDCSettings
	h.call(t, "oidc/settings", nil, 200, &after)
	if len(after.Mappings) != 1 || !after.Mappings[0].Linked {
		t.Fatal("account link not visible")
	}
}
