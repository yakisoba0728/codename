// Package oidc is an in-memory provider for authorization-code tests. No
// network, test server, browser, persistent keys or real accounts are used.
package oidc

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/ports/outbound"
)

const (
	Issuer   = "https://login.example.test/tenant"
	ClientID = "codename"
	Subject  = "test-subject-A"
)

type Provider struct {
	key                                      *rsa.PrivateKey
	secret, challenge, nonce, code, redirect string
	Claims, Metadata                         map[string]any
	BadSignature, Redirect                   bool
	Exchanges                                int
}

func New(t testing.TB, secret string) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &Provider{key: key, secret: secret, Claims: make(map[string]any), Metadata: make(map[string]any)}
}

func (p *Provider) Authorize(t testing.TB, address, callback string) (string, string) {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil || u.Scheme+"://"+u.Host+u.Path != Issuer+"/authorize" {
		t.Fatal("unexpected authorization endpoint")
	}
	q := u.Query()
	if q.Get("client_id") != ClientID || q.Get("response_type") != "code" || q.Get("scope") != "openid" || q.Get("redirect_uri") != callback ||
		q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || len(q.Get("nonce")) != 43 || len(q.Get("state")) != 43 ||
		q.Has("code_verifier") || q.Has("client_secret") || p.secret != "" && strings.Contains(address, p.secret) {
		t.Fatal("wrong authorization parameters")
	}
	p.challenge, p.nonce, p.redirect, p.code = q.Get("code_challenge"), q.Get("nonce"), callback, rand.Text()
	return q.Get("state"), p.code
}

var errRefused = errors.New("synthetic provider refused request")

func (p *Provider) Do(_ context.Context, dest outbound.ApprovedDestination, req outbound.BoundedRequest) (outbound.BoundedResponse, error) {
	if _, err := dest.ResolveURL(req.URL); err != nil || req.FollowRedirects || req.Limit <= 0 || req.Limit > 512<<10 {
		return outbound.BoundedResponse{}, errRefused
	}
	if p.Redirect {
		return outbound.BoundedResponse{Status: 302, Header: map[string][]string{"Location": {"https://other.example.test"}}}, nil
	}
	switch req.Method + " " + req.URL {
	case "GET " + Issuer + "/.well-known/openid-configuration":
		meta := map[string]any{"issuer": Issuer, "authorization_endpoint": Issuer + "/authorize", "jwks_uri": Issuer + "/keys", "token_endpoint": Issuer + "/token",
			"response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"none", "client_secret_basic"}, "id_token_signing_alg_values_supported": []string{"RS256"}}
		maps.Copy(meta, p.Metadata)
		return response(meta)
	case "GET " + Issuer + "/keys":
		return response(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "use": "sig", "kid": "test", "alg": "RS256", "e": "AQAB", "n": encode(p.key.N.Bytes())}}})
	case "POST " + Issuer + "/token":
		return p.token(req)
	}
	return outbound.BoundedResponse{}, errRefused
}

func response(v any) (outbound.BoundedResponse, error) {
	data, err := json.Marshal(v)
	return outbound.BoundedResponse{Status: 200, Header: map[string][]string{"Content-Type": {"application/json"}}, Body: data}, err
}

func encode(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

func (p *Provider) validClient(req outbound.BoundedRequest, form url.Values) bool {
	auth := req.Header["Authorization"]
	if p.secret != "" {
		expected := "Basic " + base64.StdEncoding.EncodeToString([]byte(ClientID+":"+url.QueryEscape(p.secret)))
		return len(auth) == 1 && auth[0] == expected
	}
	return len(auth) == 0 && form.Get("client_id") == ClientID
}

func (p *Provider) token(req outbound.BoundedRequest) (outbound.BoundedResponse, error) {
	p.Exchanges++
	form, err := url.ParseQuery(string(req.Body))
	proof := sha256.Sum256([]byte(form.Get("code_verifier")))
	if err != nil || p.code == "" || form.Get("code") != p.code || form.Get("grant_type") != "authorization_code" || form.Get("redirect_uri") != p.redirect ||
		encode(proof[:]) != p.challenge || form.Has("client_secret") || !p.validClient(req, form) {
		return outbound.BoundedResponse{}, errRefused
	}
	p.code = ""
	now := time.Now()
	claims := map[string]any{"iss": Issuer, "aud": ClientID, "sub": Subject, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "nonce": p.nonce, "email": "owner", "groups": []string{"admin"}}
	maps.Copy(claims, p.Claims)
	raw, err := json.Marshal(claims)
	if err != nil {
		return outbound.BoundedResponse{}, err
	}
	body := encode([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`)) + "." + encode(raw)
	hash := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, hash[:])
	if err != nil {
		return outbound.BoundedResponse{}, err
	}
	if p.BadSignature {
		sig[0] ^= 1
	}
	return response(map[string]any{"access_token": rand.Text(), "token_type": "Bearer", "id_token": body + "." + encode(sig)})
}
