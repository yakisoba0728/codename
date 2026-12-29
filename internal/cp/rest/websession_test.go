package rest

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/audit"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// Handler-level tests for the web cookie session (ruling web-ui-v02 R-1,
// R-4; R-6 5 and 6). They run the generated router with the real identity
// service over an in-memory session store.

const (
	webOrigin    = "https://manage.example.test"
	movedOrigin  = "https://manage.example.test:8443"
	webChallenge = `{"challengeToken":"cdn_login_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","recoveryCode":"cdn_recovery_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"`
	webLogsPath  = "/api/v1/organizations/00000000-0000-4000-8000-000000000011/projects/00000000-0000-4000-8000-000000000012" +
		"/environments/00000000-0000-4000-8000-000000000013/applications/00000000-0000-4000-8000-000000000014/logs"
)

// webStore keeps one owner and its sessions. Every login challenge belongs to
// the owner and every recovery code is accepted, so a test can sign in
// without TOTP material.
type webStore struct {
	identity.Store
	identity.Rows
	mu       sync.Mutex
	user     identity.User
	sessions map[work.Digest]identity.Session
	logins   int
}

func newWebStore() *webStore {
	return &webStore{
		user:     identity.User{ID: model.SubjectID(work.ID{5}), Account: "owner", CredentialGeneration: 1},
		sessions: make(map[work.Digest]identity.Session),
	}
}

func (s *webStore) InIdentityTx(ctx context.Context, _ work.ID, fn func(context.Context, identity.Rows) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(ctx, s)
}

func (s *webStore) TrustGeneration(context.Context) (work.Generation, error) { return 1, nil }

func (s *webStore) OIDCPolicy(context.Context, bool) (identity.OIDCPolicy, error) {
	return identity.OIDCPolicy{Generation: 1}, nil
}

func (s *webStore) User(_ context.Context, subject model.SubjectID) (identity.User, error) {
	if subject != s.user.ID {
		return identity.User{}, nil
	}
	return s.user, nil
}

// UpdateUser records a recovery-code login. A real recovery login revokes
// every earlier session through the credential generation; the fake carries
// open sessions over so a test can hold several at once.
func (s *webStore) UpdateUser(_ context.Context, user identity.User) error {
	s.user = user
	for mac, session := range s.sessions {
		session.CredentialGeneration = user.CredentialGeneration
		s.sessions[mac] = session
	}
	return nil
}

func (s *webStore) LoginChallenge(_ context.Context, mac work.Digest) (identity.LoginChallenge, error) {
	return identity.LoginChallenge{ID: model.ChallengeID(work.ID{7}), MAC: mac, UserID: s.user.ID,
		Generation: s.user.CredentialGeneration, TrustGeneration: 1, ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func (s *webStore) DeleteLoginChallenge(context.Context, model.ChallengeID) error {
	s.logins++
	return nil
}

func (s *webStore) ConsumeRecoveryCode(context.Context, model.SubjectID, work.Digest, time.Time) (bool, error) {
	return true, nil
}

func (s *webStore) InsertSession(_ context.Context, session identity.Session) error {
	s.sessions[session.MAC] = session
	return nil
}

func (s *webStore) SessionByMAC(_ context.Context, mac work.Digest) (identity.Session, error) {
	return s.sessions[mac], nil
}

func (s *webStore) UpdateSession(_ context.Context, session identity.Session) error {
	s.sessions[session.MAC] = session
	return nil
}

func (s *webStore) AppendIdentityEvent(context.Context, audit.IdentityEvent) error { return nil }

func (s *webStore) expireAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for mac, session := range s.sessions {
		session.ExpiresAt = time.Now().Add(-time.Second)
		s.sessions[mac] = session
	}
}

type webBackend struct{ IdentityBackend }

func (webBackend) WithSession(ctx context.Context, _ ports.HumanSession) context.Context { return ctx }

func (webBackend) AuthorizeOrganization(context.Context, work.ID, model.SubjectID) error { return nil }

type webHierarchy struct{ ports.HierarchyReader }

// idleSource is a follow stream with nothing to send: it keeps rechecking
// access until the stream ends.
type idleSource struct{}

func (idleSource) Bounds(context.Context, observability.Filter) (observability.Bounds, error) {
	return observability.Bounds{}, nil
}

func (idleSource) Next(context.Context, observability.Filter, uint64, uint64) (observability.Item, error) {
	return observability.Item{}, io.EOF
}

func (idleSource) CheckLogSelection(context.Context, observability.Target) error { return nil }

type webFixture struct {
	store   *webStore
	service *identity.Service
	audit   webAudit
}

// webAudit keeps the request audit entries the routers write.
type webAudit struct {
	mu      sync.Mutex
	entries []ports.RequestAudit
}

func (*webAudit) AppendAuthenticationSummaries(context.Context, []ports.AuthenticationSummary) error {
	return nil
}

func (*webAudit) StartAuthenticationSummaryRun(context.Context, work.ID, time.Time) error { return nil }

func (*webAudit) EndAuthenticationSummaryRun(context.Context, work.ID) error { return nil }

func (a *webAudit) AppendRequestAudit(_ context.Context, entry ports.RequestAudit) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, entry)
	return nil
}

func (a *webAudit) rejected(action ports.Action) []ports.RequestAudit {
	a.mu.Lock()
	defer a.mu.Unlock()
	var found []ports.RequestAudit
	for _, entry := range a.entries {
		if entry.Action == action && entry.Code != "" {
			found = append(found, entry)
		}
	}
	return found
}

func newWebFixture(t *testing.T) *webFixture {
	t.Helper()
	store := newWebStore()
	material := [32]byte{9}
	key := secretvalue.New(material[:])
	t.Cleanup(key.Destroy)
	service, err := identity.New(store, clock.Real{}, id.Random{}, work.ID{3}, key)
	if err != nil {
		t.Fatal(err)
	}
	return &webFixture{store: store, service: service}
}

// routers serves the fixture's identity service on one management origin.
func (f *webFixture) routers(t *testing.T, origin string) *Routers {
	t.Helper()
	deps := IdentityDependencies(f.service, webBackend{}, model.InstallAction{},
		func(context.Context) (AccessState, error) { return AccessState{}, nil })
	deps.RequestAudit = &f.audit
	deps.Hierarchy, deps.StreamSource, deps.HierarchyInstallation = webHierarchy{}, idleSource{}, work.ID{3}
	deps.Edge = &EdgeServices{TailnetClaim: func(context.Context, ports.TenantScope, ports.HumanSession, work.ID, model.OperationID, ports.StepUpToken) (secretvalue.Value, time.Time, error) {
		return secretvalue.Value{}, time.Time{}, errcode.PLATFORM001
	}}
	routers, err := New(t.Context(), Config{ManagementOrigin: origin, AccessProfile: "local"}, deps)
	if err != nil {
		t.Fatal(err)
	}
	return routers
}

// browser returns the headers the web client sends on a same-origin fetch.
func browser(cookie string) http.Header {
	header := http.Header{}
	header.Set("Accept", "application/json")
	header.Set("Sec-Fetch-Site", "same-origin")
	header.Set("X-Codename-Client", "web")
	if cookie != "" {
		header.Set("Cookie", "theme=dark; "+sessionCookieName+"="+cookie)
	}
	return header
}

// browserWrite adds what a state-changing fetch carries.
func browserWrite(cookie, csrf, origin string) http.Header {
	header := browser(cookie)
	header.Set("Origin", origin)
	if csrf != "" {
		header.Set(csrfHeader, csrf)
	}
	return header
}

func serve(t *testing.T, handler http.Handler, origin, method, path, body string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequestWithContext(t.Context(), method, path, reader)
	r.Host = mustValue(url.Parse(origin)).Host
	r.Header = header.Clone()
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func mustValue[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func problemCode(t *testing.T, w *httptest.ResponseRecorder) errcode.Code {
	t.Helper()
	var problem struct{ Code errcode.Code }
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
		t.Fatalf("status %d without a problem body: %s", w.Code, w.Body)
	}
	return problem.Code
}

func expectProblem(t *testing.T, w *httptest.ResponseRecorder, code errcode.Code) {
	t.Helper()
	entry, _ := errcode.Lookup(code)
	if got := problemCode(t, w); got != code || w.Code != entry.HTTPStatus {
		t.Fatalf("got %d %s, want %d %s: %s", w.Code, got, entry.HTTPStatus, code, w.Body)
	}
}

func webLogin(t *testing.T, handler http.Handler, origin string) (cookie, csrf string) {
	t.Helper()
	w := serve(t, handler, origin, http.MethodPost, "/api/v1/auth/login/verify",
		webChallenge+`,"sessionTransport":"cookie"}`, browserWrite("", "", origin))
	if w.Code != http.StatusOK {
		t.Fatalf("cookie login: %d %s", w.Code, w.Body)
	}
	values := w.Result().Header.Values("Set-Cookie")
	if len(values) != 1 {
		t.Fatalf("cookie login set %d cookies", len(values))
	}
	value, ok := strings.CutPrefix(values[0], sessionCookieName+"=")
	if !ok || !strings.HasSuffix(value, "; Path=/; Secure; HttpOnly; SameSite=Strict") {
		t.Fatalf("session cookie attributes: %q", values[0])
	}
	cookie = strings.TrimSuffix(value, "; Path=/; Secure; HttpOnly; SameSite=Strict")
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, leaked := body["sessionToken"]; leaked || strings.Contains(w.Body.String(), "cdn_session_") {
		t.Fatalf("cookie login returned the session credential in the body: %s", w.Body)
	}
	csrf, _ = body["csrfToken"].(string)
	if csrf == "" || strings.ContainsAny(cookie, "; ") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cookie login reply: %s %v", w.Body, w.Header())
	}
	return cookie, csrf
}

func bearerLogin(t *testing.T, handler http.Handler) string {
	t.Helper()
	w := serve(t, handler, webOrigin, http.MethodPost, "/api/v1/auth/login/verify", webChallenge+"}", http.Header{"Accept": {"application/json"}})
	var body struct {
		SessionToken string
		CsrfToken    *string
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.SessionToken == "" ||
		body.CsrfToken != nil || len(w.Result().Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("bearer login: %d %s %v", w.Code, w.Body, w.Header())
	}
	return body.SessionToken
}

func sessionCSRF(t *testing.T, w *httptest.ResponseRecorder) *string {
	t.Helper()
	var status struct{ CsrfToken *string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &status) != nil || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("getSession: %d %s", w.Code, w.Body)
	}
	return status.CsrfToken
}

func TestWebLoginSetsHostCookieAndReloadRecoversCSRF(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, csrf := webLogin(t, api, webOrigin)

	// A reloaded page keeps the cookie but not the token in script memory;
	// getSession on the cookie session hands the same token back.
	got := sessionCSRF(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)))
	if got == nil || *got != csrf {
		t.Fatalf("getSession CSRF token = %v, want the login's", got)
	}

	// Bearer sessions are unchanged: no fetch metadata, no cookie, no CSRF token.
	token := bearerLogin(t, api)
	w := serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "",
		http.Header{"Accept": {"application/json"}, "Authorization": {"Bearer " + token}})
	if sessionCSRF(t, w) != nil {
		t.Fatalf("bearer getSession carried a CSRF token: %s", w.Body)
	}
}

func TestWebLoginNeedsSameOriginRequest(t *testing.T) {
	f := newWebFixture(t)
	routers := f.routers(t, webOrigin)
	body := webChallenge + `,"sessionTransport":"cookie"}`
	for name, edit := range map[string]func(http.Header){
		"no Origin":           func(h http.Header) { h.Del("Origin") },
		"cross-site":          func(h http.Header) { h.Set("Sec-Fetch-Site", "cross-site") },
		"same-site":           func(h http.Header) { h.Set("Sec-Fetch-Site", "same-site") },
		"no fetch metadata":   func(h http.Header) { h.Del("Sec-Fetch-Site") },
		"no web client":       func(h http.Header) { h.Del("X-Codename-Client") },
		"two Origin headers":  func(h http.Header) { h.Add("Origin", webOrigin) },
		"user-initiated none": func(h http.Header) { h.Set("Sec-Fetch-Site", "none") },
	} {
		t.Run(name, func(t *testing.T) {
			header := browserWrite("", "", webOrigin)
			edit(header)
			w := serve(t, routers.management, webOrigin, http.MethodPost, "/api/v1/auth/login/verify", body, header)
			expectProblem(t, w, errcode.AUTH002)
			if len(w.Result().Header.Values("Set-Cookie")) != 0 {
				t.Fatal("refused login set a cookie")
			}
		})
	}
	t.Run("another origin", func(t *testing.T) {
		w := serve(t, routers.management, webOrigin, http.MethodPost, "/api/v1/auth/login/verify", body,
			browserWrite("", "", "https://evil.example.test"))
		expectProblem(t, w, errcode.AUTH002)
	})
	t.Run("local socket", func(t *testing.T) {
		header := browserWrite("", "", webOrigin)
		header.Del("Origin")
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/auth/login/verify", strings.NewReader(body))
		r.Host, r.Header = "unix.invalid", header
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		routers.unix.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound && w.Code != http.StatusForbidden {
			t.Fatalf("local socket accepted the cookie transport: %d %s", w.Code, w.Body)
		}
	})
	if f.store.logins != 0 || len(f.store.sessions) != 0 {
		t.Fatalf("refused cookie logins spent %d challenges and issued %d sessions", f.store.logins, len(f.store.sessions))
	}
}

func TestWebSessionRejectsAmbiguousCredentials(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, _ := webLogin(t, api, webOrigin)
	token := bearerLogin(t, api)
	for name, header := range map[string]http.Header{
		"cookie and bearer": func() http.Header {
			h := browser(cookie)
			h.Set("Authorization", "Bearer "+token)
			return h
		}(),
		"two cookies in one header": func() http.Header {
			h := browser(cookie)
			h.Set("Cookie", sessionCookieName+"="+cookie+"; "+sessionCookieName+"="+cookie)
			return h
		}(),
		"two cookie headers": func() http.Header {
			h := browser(cookie)
			h.Add("Cookie", sessionCookieName+"=x")
			return h
		}(),
		"malformed second copy": func() http.Header {
			h := browser(cookie)
			h.Set("Cookie", sessionCookieName+"="+cookie+"; "+sessionCookieName+"=\"a b\"")
			return h
		}(),
		"bare session token": browser(strings.SplitN(cookie, ".", 2)[0]),
		"automation token":   browser("cdn_pat_" + strings.Repeat("A", 43) + "." + strings.SplitN(cookie, ".", 2)[1]),
	} {
		t.Run(name, func(t *testing.T) {
			expectProblem(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", header), errcode.AUTH001)
		})
	}
}

func TestWebSessionCannotObtainNewCredentials(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, csrf := webLogin(t, api, webOrigin)
	// These operations return a new credential in their body, which a
	// script in the page could carry off past the session's end, so the
	// contract leaves the cookie out of them.
	const org = "/api/v1/organizations/00000000-0000-4000-8000-000000000011"
	for _, target := range []struct{ name, path, body string }{
		{"reauthenticate", "/api/v1/auth/reauth", `{"password":"test-only password value","totp":"123456"}`},
		{"createToken", org + "/tokens", `{"kind":"pat","scopes":["organizations:read"]}`},
		{"issueTailnetJoin", org + "/servers/00000000-0000-4000-8000-000000000015/tailnet-join",
			`{"operationRef":"00000000-0000-4000-8000-000000000016"}`},
	} {
		t.Run(target.name, func(t *testing.T) {
			header := browserWrite(cookie, csrf, webOrigin)
			header.Set("Idempotency-Key", "web-session-credential-test")
			header.Set("Codename-Step-Up", strings.Repeat("A", 43))
			expectProblem(t, serve(t, api, webOrigin, http.MethodPost, target.path, target.body, header), errcode.AUTH001)
		})
	}
}

func TestWebSessionReadsNeedFetchMetadata(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, _ := webLogin(t, api, webOrigin)
	logs := webLogsPath + "?follow=true"
	for _, target := range []struct{ name, path, accept string }{
		{"getSession", "/api/v1/auth/session", "application/json"},
		{"getAccess", "/api/v1/access", "application/json"},
		{"NDJSON getAppLogs", logs, "application/x-ndjson"},
	} {
		for name, edit := range map[string]func(http.Header){
			"cross-site":        func(h http.Header) { h.Set("Sec-Fetch-Site", "cross-site") },
			"same-site":         func(h http.Header) { h.Set("Sec-Fetch-Site", "same-site") },
			"no fetch metadata": func(h http.Header) { h.Del("Sec-Fetch-Site") },
			"no web client":     func(h http.Header) { h.Del("X-Codename-Client") },
			"other web client":  func(h http.Header) { h.Set("X-Codename-Client", "cli") },
		} {
			t.Run(target.name+" "+name, func(t *testing.T) {
				header := browser(cookie)
				header.Set("Accept", target.accept)
				edit(header)
				expectProblem(t, serve(t, api, webOrigin, http.MethodGet, target.path, "", header), errcode.AUTH002)
			})
		}
	}
	header := browser(cookie)
	if w := serve(t, api, webOrigin, http.MethodGet, "/api/v1/access", "", header); w.Code != http.StatusOK {
		t.Fatalf("same-origin cookie read: %d %s", w.Code, w.Body)
	}
}

func TestWebSessionStateChangesNeedCSRFAndOrigin(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, csrf := webLogin(t, api, webOrigin)
	_, otherCSRF := webLogin(t, api, webOrigin)
	logout := func(header http.Header) *httptest.ResponseRecorder {
		return serve(t, api, webOrigin, http.MethodPost, "/api/v1/auth/logout", "{}", header)
	}
	for name, header := range map[string]http.Header{
		"no CSRF token":           browserWrite(cookie, "", webOrigin),
		"another session's token": browserWrite(cookie, otherCSRF, webOrigin),
		"truncated token":         browserWrite(cookie, csrf[1:], webOrigin),
		"no Origin": func() http.Header {
			h := browserWrite(cookie, csrf, webOrigin)
			h.Del("Origin")
			return h
		}(),
		"another origin":   browserWrite(cookie, csrf, "https://evil.example.test"),
		"two CSRF headers": func() http.Header { h := browserWrite(cookie, csrf, webOrigin); h.Add(csrfHeader, csrf); return h }(),
		"cross-site fetch": func() http.Header {
			h := browserWrite(cookie, csrf, webOrigin)
			h.Set("Sec-Fetch-Site", "cross-site")
			return h
		}(),
		"same-site fetch": func() http.Header {
			h := browserWrite(cookie, csrf, webOrigin)
			h.Set("Sec-Fetch-Site", "same-site")
			return h
		}(),
		"no web client tag": func() http.Header { h := browserWrite(cookie, csrf, webOrigin); h.Del("X-Codename-Client"); return h }(),
	} {
		t.Run(name, func(t *testing.T) {
			w := logout(header)
			expectProblem(t, w, errcode.AUTH002)
			if len(w.Result().Header.Values("Set-Cookie")) != 0 {
				t.Fatal("refused logout cleared the cookie")
			}
		})
	}
	if w := serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)); w.Code != http.StatusOK {
		t.Fatalf("a refused logout ended the session: %d %s", w.Code, w.Body)
	}

	w := logout(browserWrite(cookie, csrf, webOrigin))
	if w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", w.Code, w.Body)
	}
	if got := w.Result().Header.Values("Set-Cookie"); len(got) != 1 ||
		got[0] != sessionCookieName+"=; Max-Age=0; Path=/; Secure; HttpOnly; SameSite=Strict" {
		t.Fatalf("logout did not clear the cookie: %q", got)
	}
	expectProblem(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)), errcode.AUTH001)
}

func TestWebSessionSharesExpiryWithBearer(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, _ := webLogin(t, api, webOrigin)
	f.store.expireAll()
	expectProblem(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)), errcode.AUTH001)
}

func TestWebSessionEndsWhenManagementOriginChanges(t *testing.T) {
	f := newWebFixture(t)
	before := f.routers(t, webOrigin).management
	cookie, csrf := webLogin(t, before, webOrigin)

	// SEC-REQ-028: the same installation, session store and session now
	// served on another management origin (here the port moved, which the
	// browser does not separate cookies by).
	after := f.routers(t, movedOrigin).management
	expectProblem(t, serve(t, after, movedOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)), errcode.AUTH001)
	expectProblem(t, serve(t, after, movedOrigin, http.MethodPost, "/api/v1/auth/logout", "{}",
		browserWrite(cookie, csrf, movedOrigin)), errcode.AUTH001)
	newCookie, _ := webLogin(t, after, movedOrigin)
	if w := serve(t, after, movedOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(newCookie)); w.Code != http.StatusOK {
		t.Fatalf("new login on the new origin: %d %s", w.Code, w.Body)
	}
}

func TestWebSessionTokenIsNoBearerCredential(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, _ := webLogin(t, api, webOrigin)

	// The token part of a leaked cookie skips the browser checks as a bearer
	// credential; the web session is stored where a bearer lookup cannot
	// find it (SEC-REQ-028 binds the session, not only the cookie).
	token, _, _ := strings.Cut(cookie, ".")
	asBearer := http.Header{"Accept": {"application/json"}, "Authorization": {"Bearer " + token}}
	moved := f.routers(t, movedOrigin).management
	for _, target := range []struct {
		name, origin, method, path string
		handler                    http.Handler
	}{
		{"getSession", webOrigin, http.MethodGet, "/api/v1/auth/session", api},
		{"getAccess", webOrigin, http.MethodGet, "/api/v1/access", api},
		{"getAppLogs", webOrigin, http.MethodGet, webLogsPath, api},
		{"logout", webOrigin, http.MethodPost, "/api/v1/auth/logout", api},
		{"getSession on a moved origin", movedOrigin, http.MethodGet, "/api/v1/auth/session", moved},
	} {
		t.Run(target.name, func(t *testing.T) {
			body := ""
			if target.method == http.MethodPost {
				body = "{}"
			}
			expectProblem(t, serve(t, target.handler, target.origin, target.method, target.path, body, asBearer), errcode.AUTH001)
		})
	}
	if w := serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)); w.Code != http.StatusOK {
		t.Fatalf("the cookie stopped working after bearer attempts: %d %s", w.Code, w.Body)
	}

	// Nor does a bearer session travel in the cookie, even with a valid tag.
	issued := secretvalue.New([]byte(bearerLogin(t, api)))
	t.Cleanup(issued.Destroy)
	wrapped := mustValue(f.service.WebSessionCookie(issued, webOrigin))
	expectProblem(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(wrapped)), errcode.AUTH001)
}

func TestWebSessionNamesSubjectOfRejectedRequest(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	cookie, _ := webLogin(t, api, webOrigin)
	var status struct{ SubjectRef string }
	if w := serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", browser(cookie)); json.Unmarshal(w.Body.Bytes(), &status) != nil {
		t.Fatalf("getSession: %d %s", w.Code, w.Body)
	}

	// A request that fails validation before authorization still names the
	// cookie session's subject, as a bearer request does.
	header := browser(cookie)
	header.Set("Accept", "text/html")
	expectProblem(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", header), errcode.REQ005)
	// Without the browser checks the cookie names no one.
	header.Del("Sec-Fetch-Site")
	expectProblem(t, serve(t, api, webOrigin, http.MethodGet, "/api/v1/auth/session", "", header), errcode.REQ005)

	entries := f.audit.rejected("getSession")
	if len(entries) != 1 || entries[0].Code != string(errcode.REQ005) || work.ID(entries[0].Subject).String() != status.SubjectRef {
		t.Fatalf("rejected request audit = %+v, want one %s entry for %s", entries, errcode.REQ005, status.SubjectRef)
	}
}

func TestWebSessionNDJSONEndsOnRevocation(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	for name, end := range map[string]func(t *testing.T, cookie, csrf string){
		"logout": func(t *testing.T, cookie, csrf string) {
			if w := serve(t, api, webOrigin, http.MethodPost, "/api/v1/auth/logout", "{}", browserWrite(cookie, csrf, webOrigin)); w.Code != http.StatusNoContent {
				t.Fatalf("logout: %d %s", w.Code, w.Body)
			}
		},
		"expiry": func(*testing.T, string, string) { f.store.expireAll() },
	} {
		t.Run(name, func(t *testing.T) {
			cookie, csrf := webLogin(t, api, webOrigin)
			lines := openLogStream(t, server, cookie)
			// The stream rechecks the session about once a second while idle;
			// a live session keeps it open.
			select {
			case line := <-lines:
				t.Fatalf("stream ended before %s: %s", name, line)
			case <-time.After(2500 * time.Millisecond):
			}
			end(t, cookie, csrf)
			var line []byte
			select {
			case line = <-lines:
			case <-time.After(15 * time.Second):
				t.Fatalf("stream did not end after %s", name)
			}
			var record struct{ Kind, Reason string }
			if err := json.Unmarshal(line, &record); err != nil || record.Kind != "end" || record.Reason != "revoked" {
				t.Fatalf("stream end after %s = %q", name, line)
			}
		})
	}
}

// openLogStream opens a follow NDJSON log stream on a cookie session and
// delivers its first line.
func openLogStream(t *testing.T, server *httptest.Server, cookie string) <-chan []byte {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+webLogsPath+"?follow=true", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host, r.Header = "manage.example.test", browser(cookie)
	r.Header.Set("Accept", "application/x-ndjson")
	response, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != observability.NDJSONContentType {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("cookie NDJSON stream: %d %s", response.StatusCode, body)
	}
	lines := make(chan []byte, 1)
	go func() {
		line, _ := bufio.NewReader(response.Body).ReadBytes('\n')
		lines <- line
	}()
	return lines
}

func TestSessionCookieValuesCountsEveryCopy(t *testing.T) {
	header := http.Header{"Cookie": {
		"a=1; " + sessionCookieName + "=one;" + sessionCookieName + "=\"two\"",
		"__host-codename-session=other-case; " + sessionCookieName + "=",
	}}
	if got := sessionCookieValues(header); len(got) != 3 || got[0] != "one" {
		t.Fatalf("cookie copies = %q", got)
	}
	if got := sessionCookieValues(http.Header{}); got != nil {
		t.Fatalf("no cookie = %q", got)
	}
}
