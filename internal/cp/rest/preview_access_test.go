package rest

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestPreviewManagementBoundary(t *testing.T) {
	const origin = "https://admin.example.test"
	scope := previewaccess.Scope{Installation: work.ID{1}, Organization: work.ID{2}, Group: work.ID{3}, Agent: work.ID{4}, Enrollment: 1, Zone: "pr.example.test"}
	server := func() *strictServer {
		return &strictServer{
			config: Config{ManagementOrigin: origin, TLSTermination: "local"},
			deps: Dependencies{HierarchyInstallation: scope.Installation, Identity: &IdentityHandlers{}, RequestAudit: &webAudit{},
				PreviewAccess: &PreviewAccess{Scope: scope, Key: make(ed25519.PublicKey, ed25519.PublicKeySize),
					Sign: func(context.Context, work.ID, work.ID) (string, error) {
						t.Fatal("unexpected signer call")
						return "", nil
					}}},
		}
	}
	request := func() *http.Request {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/preview", nil)
		req.Host = "admin.example.test"
		req.Header.Set("Origin", origin)
		req.TLS = &tls.ConnectionState{}
		return req
	}
	if !server().allowPreviewRequest(request()) {
		t.Fatal("expected HTTPS management access")
	}
	for name, mutate := range map[string]func(*strictServer, *http.Request){
		"unset":               func(s *strictServer, _ *http.Request) { s.deps.PreviewAccess = nil },
		"no audit":            func(s *strictServer, _ *http.Request) { s.deps.RequestAudit = nil },
		"no identity":         func(s *strictServer, _ *http.Request) { s.deps.Identity = nil },
		"other installation":  func(s *strictServer, _ *http.Request) { s.deps.HierarchyInstallation = work.ID{5} },
		"no signer":           func(s *strictServer, _ *http.Request) { s.deps.PreviewAccess.Sign = nil },
		"other origin":        func(_ *strictServer, r *http.Request) { r.Header.Set("Origin", "https://another.example.test") },
		"multiple origins":    func(_ *strictServer, r *http.Request) { r.Header.Add("Origin", origin) },
		"other host":          func(_ *strictServer, r *http.Request) { r.Host = "another.example.test" },
		"query":               func(_ *strictServer, r *http.Request) { r.URL.RawQuery = "code=abc" },
		"ambiguous path":      func(_ *strictServer, r *http.Request) { r.URL.RawPath = "/api%2fv1/preview" },
		"shared preview zone": func(s *strictServer, _ *http.Request) { s.deps.PreviewAccess.Scope.Zone = "example.test" },
		"same preview zone":   func(s *strictServer, _ *http.Request) { s.deps.PreviewAccess.Scope.Zone = "admin.example.test" },
		"unencrypted":         func(_ *strictServer, r *http.Request) { r.TLS = nil },
		"remote proxy": func(s *strictServer, r *http.Request) {
			s.config.TLSTermination = "edge"
			r.Header.Set("X-Forwarded-For", "127.0.0.1")
			r.RemoteAddr = "192.0.2.13:3115"
		},
		"unix": func(s *strictServer, _ *http.Request) { s.config.TLSTermination = "unix" },
	} {
		t.Run(name, func(t *testing.T) {
			s, r := server(), request()
			mutate(s, r)
			if s.allowPreviewRequest(r) {
				t.Fatal("accepted invalid management request")
			}
		})
	}
	s, r := server(), request()
	s.config.TLSTermination = "edge"
	r.TLS = nil
	r.Header.Del("Origin")
	r.RemoteAddr = "[::1]:3100"
	if !s.allowPreviewRequest(r) {
		t.Fatal("expected loopback TLS terminator on the configured origin")
	}
}
