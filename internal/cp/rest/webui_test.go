package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
)

func webUIRouter(t *testing.T) http.Handler {
	t.Helper()
	origin, err := middleware.ManagementOrigin("https://codename.example.test:7400")
	if err != nil {
		t.Fatal(err)
	}
	// The same chain register builds: request metadata first, then the routes.
	mux := chi.NewRouter()
	mux.Use(requestMetadata)
	mux.NotFound(notFound)
	mux.MethodNotAllowed(notFound)
	if err := mountWebUI(mux, origin); err != nil {
		t.Fatal(err)
	}
	return mux
}

func webUIRequest(handler http.Handler, method, target, host string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, target, nil)
	req.Host = host
	for name, values := range header {
		req.Header[name] = values
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

const managementHost = "codename.example.test:7400"

func TestWebUIServedOnManagementOrigin(t *testing.T) {
	handler := webUIRouter(t)
	index := webUIRequest(handler, http.MethodGet, "/", managementHost, nil)
	if index.Code != http.StatusOK || !strings.Contains(index.Header().Get("Content-Security-Policy"), "require-trusted-types-for 'script'") {
		t.Fatalf("index: %d %v", index.Code, index.Header())
	}
	// requestMetadata's API policy must not survive on the document.
	if index.Header().Get("Cache-Control") != "no-store" || strings.HasPrefix(index.Header().Get("Content-Security-Policy"), "default-src 'none'; frame-ancestors") {
		t.Errorf("index headers: %v", index.Header())
	}
	other := webUIRequest(handler, http.MethodGet, "/", managementHost, nil)
	if index.Header().Get("Content-Security-Policy") == other.Header().Get("Content-Security-Policy") {
		t.Error("two responses share a CSP nonce")
	}
	script := between(index.Body.String(), `src="`, `"`)
	asset := webUIRequest(handler, http.MethodGet, script, managementHost, nil)
	if asset.Code != http.StatusOK || asset.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset %s: %d %v", script, asset.Code, asset.Header())
	}
	// A same-origin fetch may carry the management Origin.
	withOrigin := webUIRequest(handler, http.MethodGet, script, managementHost, http.Header{"Origin": {"https://" + managementHost}})
	if withOrigin.Code != http.StatusOK {
		t.Errorf("asset with the management Origin: %d", withOrigin.Code)
	}
}

func TestWebUIRefusesOtherHostsAndOrigins(t *testing.T) {
	handler := webUIRouter(t)
	for name, tc := range map[string]struct {
		host   string
		header http.Header
	}{
		"app host":        {"app.example.test", nil},
		"upload origin":   {"uploads.example.test:7400", nil},
		"preview host":    {"pr-12.preview.example.test", nil},
		"other port":      {"codename.example.test:7401", nil},
		"other scheme":    {"codename.example.test", nil},
		"cross origin":    {managementHost, http.Header{"Origin": {"https://evil.example.test"}}},
		"two origins":     {managementHost, http.Header{"Origin": {"https://" + managementHost, "https://" + managementHost}}},
		"unix pseudohost": {"unix.invalid", nil},
	} {
		for _, target := range []string{"/", "/assets/index.js"} {
			rec := webUIRequest(handler, http.MethodGet, target, tc.host, tc.header)
			if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s: status %d, want a refusal", name, target, rec.Code)
			}
			if strings.Contains(rec.Body.String(), "<script") || rec.Header().Get("Content-Type") == "text/html; charset=utf-8" {
				t.Errorf("%s %s: served the bundle", name, target)
			}
		}
	}
}

func TestWebUIUnknownPathsAndMethods(t *testing.T) {
	handler := webUIRouter(t)
	for _, target := range []string{"/assets/nope.js", "/assets/../index.html", "/assets/", "/index.html", "/login", "/dist.sha256"} {
		if rec := webUIRequest(handler, http.MethodGet, target, managementHost, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", target, rec.Code)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		if rec := webUIRequest(handler, method, "/", managementHost, nil); rec.Code == http.StatusOK {
			t.Errorf("%s /: served", method)
		}
	}
}

func between(s, open, closing string) string {
	_, after, _ := strings.Cut(s, open)
	value, _, _ := strings.Cut(after, closing)
	return value
}
