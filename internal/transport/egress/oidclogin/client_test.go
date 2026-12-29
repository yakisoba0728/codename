package oidclogin

import (
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/testkit/oidc"
)

func request(confidential bool) identity.OIDCRequest {
	return identity.OIDCRequest{Issuer: oidc.Issuer, ClientID: oidc.ClientID, RedirectURL: "https://manage.example.test/",
		State: strings.Repeat("A", 43), Nonce: strings.Repeat("B", 43), Verifier: strings.Repeat("C", 43), Confidential: confidential}
}

func TestOIDCProviderAuthorizationCode(t *testing.T) {
	for _, secret := range []string{"", "secret-for-test:+/key"} {
		fixture := oidc.New(t, secret)
		client := New(fixture)
		req := request(secret != "")
		address, err := client.AuthorizationURL(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		state, code := fixture.Authorize(t, address, req.RedirectURL)
		if state != req.State {
			t.Fatal("lost state")
		}
		token, key := secretvalue.New([]byte(code)), secretvalue.New([]byte(secret))
		t.Cleanup(token.Destroy)
		t.Cleanup(key.Destroy)
		subject, err := client.Exchange(t.Context(), req, oidc.Issuer, token, key)
		if err != nil || subject != oidc.Subject || fixture.Exchanges != 1 {
			t.Fatalf("verified subject missing, exchanges %d, error %v", fixture.Exchanges, err)
		}
	}
}

func TestOIDCProviderClaims(t *testing.T) {
	fixture := oidc.New(t, "")
	client := New(fixture)
	for _, tc := range []struct {
		name, key string
		value     any
	}{
		{"issuer", "iss", oidc.Issuer + "/other"}, {"audience", "aud", "unrelated"}, {"missing azp", "aud", []string{oidc.ClientID, "other"}},
		{"wrong azp", "azp", "unrelated"}, {"missing subject", "sub", ""}, {"nonce", "nonce", "unrelated"},
		{"expired", "exp", time.Now().Add(-time.Minute).Unix()}, {"iat future", "iat", time.Now().Add(5 * time.Minute).Unix()},
		{"iat stale", "iat", time.Now().Add(-10 * time.Minute).Unix()}, {"token hash", "at_hash", "wrong"}, {"signature", "", nil},
		{"wrong proof", "", nil}, {"wrong response issuer", "", nil}, {"missing response issuer", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request(false)
			fixture.Claims = map[string]any{}
			if tc.key != "" {
				fixture.Claims[tc.key] = tc.value
			}
			fixture.BadSignature = tc.name == "signature"
			fixture.Metadata["authorization_response_iss_parameter_supported"] = true
			address, err := client.AuthorizationURL(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			_, code := fixture.Authorize(t, address, req.RedirectURL)
			token := secretvalue.New([]byte(code))
			defer token.Destroy()
			issuer := oidc.Issuer
			switch tc.name {
			case "wrong proof":
				req.Verifier = strings.Repeat("X", 43)
			case "wrong response issuer":
				issuer = oidc.Issuer + "/other"
			case "missing response issuer":
				issuer = ""
			}
			sub, err := client.Exchange(t.Context(), req, issuer, token, secretvalue.Value{})
			if err == nil || sub != "" || strings.Contains(err.Error(), code) {
				t.Fatal("unverified subject accepted or credential disclosed")
			}
		})
	}
}

func TestOIDCProviderBoundedDiscovery(t *testing.T) {
	fixture := oidc.New(t, "")
	client := New(fixture)
	req := request(false)
	for _, issuer := range []string{"http://id.example.test", "https://id.example.test/?key=1", "https://id.example.test/#frag", "https://user@id.example.test", "https://127.0.0.1", "https://id.example.test/tenant/../other", "https://Id.example.test", "https://id.example.test:443"} {
		if client.ValidIssuer(issuer) {
			t.Errorf("invalid issuer accepted: %q", issuer)
		}
	}
	for _, claims := range []map[string]any{
		{"issuer": "https://other.example.test"}, {"token_endpoint": "https://other.example.test/token"},
		{"jwks_uri": "https://other.example.test/jwks"}, {"authorization_endpoint": "https://other.example.test/authorize"},
		{"authorization_endpoint": oidc.Issuer + "/authorize?redirect_uri=other"}, {"code_challenge_methods_supported": []string{"plain"}},
		{"token_endpoint_auth_methods_supported": []string{"client_secret_basic"}},
	} {
		fixture.Metadata = claims
		if address, err := client.AuthorizationURL(t.Context(), req); err == nil || address != "" {
			t.Error("unexpected authorization redirect")
		}
	}
	fixture.Metadata = nil
	fixture.Redirect = true
	if address, err := client.AuthorizationURL(t.Context(), req); err == nil || address != "" {
		t.Error("redirect accepted")
	}
}
