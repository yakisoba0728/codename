// Package oidclogin implements the authorization code flow using the same
// bounded, destination-checked egress path as other control-plane clients.
package oidclogin

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports/outbound"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	responseLimit = 512 << 10
	requestLimit  = 24 << 10
)

var errDenied = errors.New("OIDC authorization was not verified")

type Client struct{ send outbound.Egress }

func New(send outbound.Egress) *Client { return &Client{send: send} }

// Only the configured HTTPS authority may serve any endpoint, including
// discovery and JWKS. No default transport, proxy, redirect or cookie jar.
func authority(issuer string) (outbound.ApprovedDestination, error) {
	u, err := url.Parse(issuer)
	if err != nil || len(issuer) > 1024 || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(issuer, "#") {
		return outbound.ApprovedDestination{}, errDenied
	}
	dest, err := outbound.ApproveDestination("https://" + u.Host)
	if err != nil {
		return dest, errDenied
	}
	canonical, err := dest.ResolveURL(issuer)
	if err != nil || canonical.String() != issuer {
		return dest, errDenied
	}
	return dest, nil
}

func (c *Client) ValidIssuer(issuer string) bool {
	_, err := authority(issuer)
	return err == nil
}

type transport struct {
	send outbound.Egress
	dest outbound.ApprovedDestination
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		defer func() { _ = r.Body.Close() }()
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, requestLimit+1))
		defer clear(body)
		if err != nil || len(body) > requestLimit {
			return nil, errDenied
		}
	}
	raw := r.URL.String()
	if _, err := t.dest.ResolveURL(raw); err != nil || (r.Method != http.MethodGet && r.Method != http.MethodPost) {
		return nil, errDenied
	}
	resp, err := t.send.Do(r.Context(), t.dest, outbound.BoundedRequest{Method: r.Method, URL: raw, Header: r.Header.Clone(), Body: body, Limit: responseLimit})
	if err != nil || resp.Status != http.StatusOK || len(resp.Body) > responseLimit {
		return nil, errDenied
	}
	return &http.Response{StatusCode: resp.Status, Header: http.Header(resp.Header), Body: io.NopCloser(bytes.NewReader(resp.Body)), Request: r}, nil
}

type metadata struct {
	JWKS           string   `json:"jwks_uri"`
	PKCE           []string `json:"code_challenge_methods_supported"`
	Methods        []string `json:"token_endpoint_auth_methods_supported"`
	ResponseIssuer bool     `json:"authorization_response_iss_parameter_supported"`
}

func (m metadata) valid(dest outbound.ApprovedDestination, endpoint oauth2.Endpoint, method string) bool {
	for _, raw := range []string{endpoint.AuthURL, endpoint.TokenURL, m.JWKS} {
		u, err := dest.ResolveURL(raw)
		if err != nil || u.String() != raw || u.RawQuery != "" || u.ForceQuery {
			return false
		}
	}
	return (m.PKCE == nil || slices.Contains(m.PKCE, "S256")) && (m.Methods == nil || slices.Contains(m.Methods, method))
}

type provider struct {
	ctx           context.Context
	config        oauth2.Config
	discovery     *oidc.Provider
	requireIssuer bool
}

func (c *Client) discover(ctx context.Context, req identity.OIDCRequest) (provider, error) {
	dest, err := authority(req.Issuer)
	if err != nil || c.send == nil {
		return provider{}, errDenied
	}
	ctx = oidc.ClientContext(ctx, &http.Client{Transport: transport{send: c.send, dest: dest}, Timeout: 8 * time.Second})
	discovery, err := oidc.NewProvider(ctx, req.Issuer)
	if err != nil {
		return provider{}, errDenied
	}
	endpoint := discovery.Endpoint()
	method := "none"
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	if req.Confidential {
		method = "client_secret_basic"
		endpoint.AuthStyle = oauth2.AuthStyleInHeader
	}
	var m metadata
	if discovery.Claims(&m) != nil || !m.valid(dest, endpoint, method) {
		return provider{}, errDenied
	}
	cfg := oauth2.Config{Endpoint: endpoint, ClientID: req.ClientID, RedirectURL: req.RedirectURL, Scopes: []string{oidc.ScopeOpenID}}
	return provider{ctx: ctx, config: cfg, discovery: discovery, requireIssuer: m.ResponseIssuer}, nil
}

func (c *Client) AuthorizationURL(ctx context.Context, req identity.OIDCRequest) (string, error) {
	p, err := c.discover(ctx, req)
	if err != nil {
		return "", errDenied
	}
	return p.config.AuthCodeURL(req.State, oidc.Nonce(req.Nonce), oauth2.S256ChallengeOption(req.Verifier)), nil
}

func (c *Client) Exchange(ctx context.Context, req identity.OIDCRequest, issuer string, code, secret secretvalue.Value) (string, error) {
	p, err := c.discover(ctx, req)
	if err != nil || (p.requireIssuer || issuer != "") && issuer != req.Issuer {
		return "", errDenied
	}
	if req.Confidential {
		if err := secret.Reveal(func(raw []byte) error { p.config.ClientSecret = string(raw); return nil }); err != nil {
			return "", errDenied
		}
	}
	var token *oauth2.Token
	if err := code.Reveal(func(raw []byte) error {
		if len(raw) > 4096 {
			return errDenied
		}
		token, err = p.config.Exchange(p.ctx, string(raw), oauth2.VerifierOption(req.Verifier))
		return err
	}); err != nil {
		return "", errDenied
	}
	return p.verify(req, token)
}

func (p provider) verify(req identity.OIDCRequest, token *oauth2.Token) (string, error) {
	raw, ok := token.Extra("id_token").(string)
	if !ok || len(raw) > 32768 {
		return "", errDenied
	}
	verifier := p.discovery.VerifierContext(p.ctx, &oidc.Config{
		ClientID: req.ClientID, SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256, oidc.PS256},
	})
	id, err := verifier.Verify(p.ctx, raw)
	if err != nil || id.Issuer != req.Issuer || id.Subject == "" || req.Nonce == "" || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(req.Nonce)) != 1 {
		return "", errDenied
	}
	now := time.Now()
	if !id.Expiry.After(now) || !id.Expiry.After(id.IssuedAt) || id.IssuedAt.Before(now.Add(-6*time.Minute)) || id.IssuedAt.After(now.Add(time.Minute)) {
		return "", errDenied
	}
	var claims struct {
		Party *string `json:"azp"`
	}
	if id.Claims(&claims) != nil || (len(id.Audience) > 1 && claims.Party == nil) || (claims.Party != nil && *claims.Party != req.ClientID) {
		return "", errDenied
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(token.AccessToken) != nil {
		return "", errDenied
	}
	return id.Subject, nil
}
