package mcpauth

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/testkit/mcpoauth"
)

const (
	origin = "https://cp.example.test:9443"
	org    = "00000000-0000-4000-8000-000000000001"
	user   = "00000000-0000-4000-8000-000000000002"
	grant  = "00000000-0000-4000-8000-000000000003"
)

var supported = map[string]string{"getApp": Read, "planAppScale": Plan, "getChangePlan": Plan}

func TestOAuthResourceToken(t *testing.T) {
	issuer := mcpoauth.New(t)
	raw := issuer.Config(t, org, user, grant, "getApp", "planAppScale")
	verifier, err := New(origin, func() ([]byte, error) { return raw, nil }, supported)
	if err != nil {
		t.Fatal(err)
	}
	run := verifier.testRequest
	token := issuer.Token(t, origin, Read+" "+Plan)
	run(t, token, nil, 204)
	run(t, "", nil, 401)
	run(t, "cdn_ai_synthetic", nil, 401)
	run(t, token, http.Header{"Authorization": {"Bearer " + token}}, 401)
	run(t, token, http.Header{"Cookie": {"cdn_session=synthetic"}}, 401)
	run(t, issuer.Token(t, origin, Plan), nil, 403)
	run(t, issuer.Token(t, origin, "admin"), nil, 401)
	run(t, issuer.Token(t, origin, Read+" "+Read), nil, 401)
	run(t, mcpoauth.New(t).Token(t, origin, Read), nil, 401)
	for _, test := range []struct {
		key    string
		value  any
		header bool
	}{
		{"iss", "https://other.example.test", false},
		{"sub", "unknown", false}, {"client_id", "other", false},
		{"aud", origin, false}, {"aud", origin + "/mcp/", false},
		{"aud", []string{origin + Path, origin + "/api"}, false},
		{"exp", time.Now().Unix(), false},
		{"exp", time.Now().Add(10 * time.Minute).Unix(), false},
		{"nbf", time.Now().Add(time.Minute).Unix(), false},
		{"iat", time.Now().Add(time.Minute).Unix(), false},
		{"cnf", map[string]string{"jkt": "proof-required"}, false},
		{"typ", "JWT", true}, {"alg", "none", true}, {"kid", "other", true},
		{"jku", "https://unknown.example.test", true}, {"crit", []string{"other"}, true},
	} {
		t.Run(test.key, func(t *testing.T) {
			run(t, issuer.Token(t, origin, Read, func(header, claims map[string]any) {
				if test.header {
					header[test.key] = test.value
				} else {
					claims[test.key] = test.value
				}
			}), nil, 401)
		})
	}
	for _, key := range []string{"iss", "aud", "exp", "nbf", "iat", "sub", "client_id", "jti", "scope"} {
		t.Run("missing_"+key, func(t *testing.T) {
			run(t, issuer.Token(t, origin, Read, func(_, claims map[string]any) {
				claims[strings.ToUpper(key)] = claims[key]
				delete(claims, key)
			}), nil, 401)
		})
	}
}

func TestBindingRevocationWithoutRestart(t *testing.T) {
	issuer := mcpoauth.New(t)
	raw := issuer.Config(t, org, user, grant, "getApp")
	unavailable := false
	loadPolicy := func() ([]byte, error) {
		if unavailable {
			return nil, errors.New("private configuration unavailable")
		}
		return raw, nil
	}
	verifier, err := New(origin, loadPolicy, supported)
	if err != nil {
		t.Fatal(err)
	}
	token := issuer.Token(t, origin, Read+" "+Plan)
	check := func(want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), "POST", Path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		verifier.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			access, ok := verifier.FromContext(r.Context())
			if !ok || !slices.Equal(access.Operations, []string{"getApp"}) {
				t.Fatal("access expanded")
			}
			w.WriteHeader(204)
		})).ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("status %d, want %d", rec.Code, want)
		}
	}
	check(204)
	raw = issuer.Config(t, org, user, grant, "getApp", "planAppScale")
	check(204)
	for _, update := range []func(*config){
		func(c *config) { c.Bindings = nil },
		func(c *config) { c.Bindings = []binding{} },
		func(c *config) { c.Bindings[0].Token = user },
		func(c *config) { c.Bindings[0].User = org },
		func(c *config) { c.Bindings[0].Organization = user },
		func(c *config) { c.Bindings[0].Operations = []string{"planAppScale"} },
		func(c *config) { c.Issuer = "https://new.example.test" },
		func(c *config) { c.KeyID = "next" },
		func(c *config) { c.PublicKey = "unknown" },
		func(c *config) { c.Revoked = []string{mcpoauth.ID} },
	} {
		raw = updated(t, issuer.Config(t, org, user, grant, "getApp"), update)
		check(401)
	}
	raw = issuer.Config(t, org, user, grant, "getApp")
	unavailable = true
	check(401)
}

func updated(t *testing.T, raw []byte, mutate func(*config)) []byte {
	t.Helper()
	var cfg config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	mutate(&cfg)
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRejectsAmbiguousOrUnsafeConfiguration(t *testing.T) {
	issuer := mcpoauth.New(t)
	raw := issuer.Config(t, org, user, grant, "getApp")
	for _, update := range []func(*config){
		func(c *config) { c.Issuer = "http://issuer.example.test" },
		func(c *config) { c.Bindings[0].Operations = []string{"getApp", "getChangePlan"} },
		func(c *config) { c.Issuer = "https://user:pw@issuer.example.test" },
		func(c *config) { c.Issuer = "https://issuer.example.test/../other" },
		func(c *config) { c.Issuer = "https://issuer.example.test/?foo=1" },
		func(c *config) { c.Issuer = "https://issuer.example.test/#x" },
		func(c *config) { c.PublicKey = "not a public key" },
		func(c *config) { c.PublicKey += c.PublicKey },
		func(c *config) { c.Bindings[0].User = "" },
		func(c *config) { c.Bindings[0].Operations = []string{"getApp", "getApp"} },
		func(c *config) { c.Bindings[0].Operations = []string{"applyChangePlan"} },
		func(c *config) { c.Bindings = append(c.Bindings, c.Bindings[0]) },
		func(c *config) { c.Bindings = append(c.Bindings, c.Bindings[0]); c.Bindings[1].Subject = "another" },
		func(c *config) { c.Bindings = append(c.Bindings, c.Bindings[0]); c.Bindings[1].Token = org },
	} {
		data := updated(t, raw, update)
		if _, err := New(origin, func() ([]byte, error) { return data, nil }, supported); err == nil {
			t.Fatal("accepted invalid config")
		}
	}
	for _, data := range [][]byte{
		bytes.Replace(raw, []byte("{"), []byte(`{"issuer":"untrusted",`), 1),
		bytes.Replace(raw, []byte("{"), []byte(`{"password":"not-allowed",`), 1),
		bytes.Repeat([]byte("x"), MaxConfigBytes+1),
	} {
		if _, err := New(origin, func() ([]byte, error) { return data, nil }, supported); err == nil {
			t.Fatal("accepted invalid file")
		}
	}
	if _, err := New("http://127.0.0.1", func() ([]byte, error) { return raw, nil }, supported); err == nil {
		t.Fatal("insecure management allowed")
	}
}

func (verifier *Verifier) testRequest(t *testing.T, token string, headers http.Header, want int) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), "POST", Path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	out := httptest.NewRecorder()
	verifier.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		access, ok := verifier.FromContext(r.Context())
		if !ok || access.AI.Token.String() != grant || !access.CanPlan || !slices.Equal(access.Operations, []string{"getApp", "planAppScale"}) {
			t.Fatal("wrong grant")
		}
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(out, req)
	if out.Code != want || token != "" && strings.Contains(out.Body.String(), token) {
		t.Fatalf("status %d, want %d", out.Code, want)
	}
	if want != 204 && !strings.Contains(out.Header().Get("WWW-Authenticate"), `resource_metadata="`+origin+MetadataPath+`"`) {
		t.Fatal("resource discovery missing")
	}
}
