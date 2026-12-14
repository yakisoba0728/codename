//go:build integration

package rest

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	headless "github.com/codename-dev/codename/internal/testkit/browser"
)

// TestWebUIBrowserSmoke is the pull-request browser smoke of the web UI (06 §11.1 UI-12, ruling web-ui-v02 R-6): a
// real headless Chrome against the management routes serving the embedded bundle and the cookie session, over TLS on
// a loopback origin. It runs where CODENAME_TEST_BROWSER names a native Chrome executable; CI's browser job sets it.
// The identity service is real; the session store and the hierarchy are the in-memory fakes of the cookie session
// tests, so this smoke covers what a browser itself enforces. The end-to-end group repeats it on the real control
// plane with hostile data (test/e2e/webui_browser_test.go).
func TestWebUIBrowserSmoke(t *testing.T) {
	executable := headless.Executable(t)
	pair, certificate := headless.SelfSigned(t)
	f := newWebFixture(t)
	server, origin := startTLS(t, pair, func(origin string) http.Handler { return f.routers(t, origin).management })
	// The same installation and sessions on another management origin: the port moved, which the browser does not
	// separate cookies by (SEC-REQ-028).
	_, moved := startTLS(t, pair, func(origin string) http.Handler { return f.routers(t, origin).management })
	attack := headless.Attack{Target: origin,
		Reads:   map[string]string{"getAccess": "/api/v1/access"},
		Streams: map[string]string{"getAppLogs follow": webLogsPath + "?follow=true"},
		Frames:  map[string]string{"index": "/", "setup guide": "/#/setup"}}
	_, attackerPort := startTLS(t, pair, func(string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, attack.HTML(t))
		})
	})
	_, port, err := net.SplitHostPort(strings.TrimPrefix(attackerPort, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	messages := headless.LoadMessages(t, headless.RepositoryRoot(t), "en")
	b := headless.Launch(t, executable, headless.Options{Trusted: []*x509.Certificate{certificate}})
	started := time.Now()
	t.Cleanup(func() { t.Logf("browser smoke took %s", time.Since(started).Round(time.Millisecond)) })

	t.Run("index nonce is fresh per answer and the login screen loads clean", func(t *testing.T) {
		page := b.NewContext(t).NewPage(t)
		seen := map[string]bool{}
		for range 3 {
			page.Goto(t, origin+"/")
			answers := page.Documents(origin + "/")
			nonce := headless.RequireIndexAnswer(t, answers[len(answers)-1])
			if seen[nonce] {
				t.Fatalf("index.html repeated the nonce %q", nonce)
			}
			seen[nonce] = true
			// The page runs under the nonce it was served with: the entry script carries it and nothing else ran.
			var scripts []string
			page.Evaluate(t, `[...document.scripts].map((s) => s.nonce)`, &scripts)
			if len(scripts) == 0 || slices.ContainsFunc(scripts, func(s string) bool { return s != nonce }) {
				t.Fatalf("scripts of the loaded page carry nonces %q, want %q", scripts, nonce)
			}
			page.Wait(t, "heading", messages.Get(t, "login.title"))
			page.Wait(t, "textbox", messages.Get(t, "login.account"))
		}
		page.RequireClean(t, "login screen")
		headless.RequireOwnOrigin(t, page, origin)
	})

	t.Run("setup guide is static and calls no API", func(t *testing.T) {
		page := b.NewContext(t).NewPage(t)
		page.Goto(t, origin+"/#/setup")
		page.Wait(t, "heading", messages.Get(t, "screen.setup"))
		page.WaitText(t, "codename-server init")
		page.Wait(t, "link", messages.Get(t, "setup.signIn"))
		headless.Quiet(t)
		if calls := headless.APIRequests(page, origin); len(calls) != 0 {
			t.Fatalf("the setup guide called the API: %v", urls(calls))
		}
		page.RequireClean(t, "setup guide")
		headless.RequireOwnOrigin(t, page, origin)
	})

	victim := b.NewContext(t)
	page := victim.NewPage(t)
	page.Goto(t, origin+"/")
	csrf := cookieLogin(t, page, messages)
	sessionCookie := requireSessionCookie(t, victim)

	t.Run("other origins change nothing, read nothing and cannot frame", func(t *testing.T) {
		for _, run := range []struct {
			name, origin string
			cookie       bool
		}{
			// SameSite=Strict keeps the cookie off a cross-site page's requests.
			{"cross-site", "https://localhost:" + port, false},
			// A same-site page of another origin (another port of the host) gets the cookie sent along; the server
			// refuses it for its fetch metadata, Origin and CSRF token.
			{"same-site", "https://127.0.0.1:" + port, true},
		} {
			t.Run(run.name, func(t *testing.T) {
				other := victim.NewPage(t)
				results := attack.Run(t, other, run.origin+"/attack")
				withCookie := headless.RequireAttackRefused(t, other, attack, results)
				if run.cookie != (withCookie > 0) {
					t.Errorf("%d attack requests carried the session cookie; want some: %v", withCookie, run.cookie)
				}
				if calls := other.Canaries(); len(calls) != 0 {
					t.Errorf("canary called: %q", calls)
				}
				requireSession(t, page, http.StatusOK)
			})
		}
	})

	t.Run("cookie requests without CSRF or with a second credential are refused", func(t *testing.T) {
		logout := func(token string) headless.FetchResult {
			headers := map[string]string{"Content-Type": "application/json", "X-Codename-Client": "web"}
			if token != "" {
				headers[csrfHeader] = token
			}
			return page.Fetch(t, "/api/v1/auth/logout", map[string]any{"method": "POST", "headers": headers, "body": "{}"})
		}
		requireProblem(t, "logout without the CSRF token", logout(""), errcode.AUTH002)
		requireProblem(t, "logout with another CSRF token", logout(strings.Repeat("A", len(csrf))), errcode.AUTH002)

		bearer := loginOverHTTP(t, server)
		both := page.Fetch(t, "/api/v1/auth/session", map[string]any{"headers": map[string]string{
			"X-Codename-Client": "web", "Authorization": "Bearer " + bearer}})
		requireProblem(t, "cookie and bearer together", both, errcode.AUTH001)
		sent := page.LastRequest(t, origin+"/api/v1/auth/session")
		if !strings.Contains(sent.Sent.Get("Cookie"), sessionCookieName+"=") || sent.Sent.Get("Authorization") == "" {
			t.Fatalf("the browser did not send both credentials: %v", sent.Sent)
		}

		// A browser keeps one __Host- cookie per name, so the duplicate goes in over HTTP as a planted cookie would.
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, origin+"/api/v1/auth/session", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header = browser(sessionCookie)
		request.Header.Add("Cookie", sessionCookieName+"="+sessionCookie)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		requireProblem(t, "two session cookies", headless.FetchResult{Status: response.StatusCode, Body: string(body)}, errcode.AUTH001)
		requireSession(t, page, http.StatusOK)
	})

	t.Run("an open log stream ends revoked when the session is", func(t *testing.T) {
		page.Evaluate(t, openStream(webLogsPath+"?follow=true"), nil)
		page.Eventually(t, "the stream to open", 10*time.Second, func() (bool, string) {
			state := streamState(t, page)
			return state.Status == http.StatusOK, state.String()
		})
		sent := page.LastRequest(t, origin+webLogsPath+"?follow=true")
		if sent.Sent.Get("Sec-Fetch-Site") != "same-origin" || !strings.Contains(sent.Sent.Get("Cookie"), sessionCookieName+"=") ||
			sent.MIME != "application/x-ndjson" {
			t.Fatalf("the stream was not a cookie NDJSON read: %v %q", sent.Sent, sent.MIME)
		}
		// The stream rechecks the session about once a second while idle; a live session keeps it open.
		time.Sleep(2500 * time.Millisecond)
		if state := streamState(t, page); state.Done || len(state.Lines) != 0 {
			t.Fatalf("the stream ended while the session was live: %s", state)
		}
		out := page.Fetch(t, "/api/v1/auth/logout", map[string]any{"method": "POST", "headers": map[string]string{
			"Content-Type": "application/json", "X-Codename-Client": "web", csrfHeader: csrf}, "body": "{}"})
		if out.Status != http.StatusNoContent {
			t.Fatalf("logout: %+v", out)
		}
		page.Eventually(t, "the stream to end", 15*time.Second, func() (bool, string) {
			state := streamState(t, page)
			return state.Done, state.String()
		})
		state := streamState(t, page)
		var end struct{ Kind, Reason string }
		if len(state.Lines) != 1 || json.Unmarshal([]byte(state.Lines[0]), &end) != nil || end.Kind != "end" || end.Reason != "revoked" {
			t.Fatalf("stream after logout: %s", state)
		}
		if slices.ContainsFunc(victim.Cookies(t), func(c headless.Cookie) bool { return c.Name == sessionCookieName }) {
			t.Fatal("logout left the session cookie in the jar")
		}
		requireSession(t, page, http.StatusUnauthorized)
		page.RequireClean(t, "victim page")
	})

	t.Run("a session ends when the management origin changes", func(t *testing.T) {
		moving := b.NewContext(t)
		before := moving.NewPage(t)
		before.Goto(t, origin+"/")
		cookieLogin(t, before, messages)
		cookie := requireSessionCookie(t, moving)

		after := moving.NewPage(t)
		after.Goto(t, moved+"/")
		after.Wait(t, "heading", messages.Get(t, "login.title"))
		probe := after.LastRequest(t, moved+"/api/v1/auth/session")
		if !strings.Contains(probe.Sent.Get("Cookie"), cookie) || probe.Status != http.StatusUnauthorized {
			t.Fatalf("the earlier cookie on the moved origin: %d sent %v", probe.Status, probe.Sent)
		}
		requireProblem(t, "the earlier session on the moved origin", after.Fetch(t, "/api/v1/auth/session",
			map[string]any{"headers": map[string]string{"X-Codename-Client": "web"}}), errcode.AUTH001)
		cookieLogin(t, after, messages)
		requireSession(t, after, http.StatusOK)
		after.RequireClean(t, "moved origin")
	})
}

// startTLS serves a handler built for its own origin over TLS on a loopback port.
func startTLS(t *testing.T, pair tls.Certificate, handler func(origin string) http.Handler) (*httptest.Server, string) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	server.Config.Handler = handler(origin)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, origin
}

// cookieLogin signs the page in as the web client does, with a cookie session, and returns the CSRF token. The fake
// store accepts the fixture's recovery code, so no TOTP is needed. It waits for the login screen first: the app has
// then had its session probe refused and stays put, rather than racing the login into its signed-in shell, which the
// fake hierarchy does not serve.
func cookieLogin(t *testing.T, page *headless.Page, messages headless.Messages) string {
	t.Helper()
	page.Wait(t, "heading", messages.Get(t, "login.title"))
	login := page.Fetch(t, "/api/v1/auth/login/verify", map[string]any{"method": "POST", "headers": map[string]string{
		"Content-Type": "application/json", "Accept": "application/json", "X-Codename-Client": "web"},
		"body": webChallenge + `,"sessionTransport":"cookie"}`})
	var body struct{ CsrfToken, SessionToken string }
	if login.Status != http.StatusOK || json.Unmarshal([]byte(login.Body), &body) != nil || body.CsrfToken == "" || body.SessionToken != "" {
		t.Fatalf("cookie login: %+v", login)
	}
	return body.CsrfToken
}

// requireSessionCookie checks the jar holds the session as a host-only, Secure, HttpOnly, SameSite=Strict cookie of
// the whole origin and returns its value.
func requireSessionCookie(t *testing.T, c *headless.Context) string {
	t.Helper()
	for _, cookie := range c.Cookies(t) {
		if cookie.Name != sessionCookieName {
			continue
		}
		if cookie.Domain != "127.0.0.1" || cookie.Path != "/" || !cookie.Secure || !cookie.HTTPOnly ||
			cookie.SameSite != "Strict" || !cookie.Session {
			t.Fatalf("session cookie as kept: %+v", cookie)
		}
		return cookie.Value
	}
	t.Fatalf("no session cookie in the jar: %+v", c.Cookies(t))
	return ""
}

// loginOverHTTP signs in as a CLI would, outside the browser, and returns the bearer session token.
func loginOverHTTP(t *testing.T, server *httptest.Server) string {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/v1/auth/login/verify",
		strings.NewReader(webChallenge+"}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var body struct{ SessionToken string }
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&body) != nil || body.SessionToken == "" {
		t.Fatalf("bearer login: %d", response.StatusCode)
	}
	return body.SessionToken
}

func requireSession(t *testing.T, page *headless.Page, status int) {
	t.Helper()
	got := page.Fetch(t, "/api/v1/auth/session", map[string]any{"headers": map[string]string{"X-Codename-Client": "web"}})
	if got.Status != status {
		t.Fatalf("getSession = %+v, want %d", got, status)
	}
}

func requireProblem(t *testing.T, what string, got headless.FetchResult, code errcode.Code) {
	t.Helper()
	entry, _ := errcode.Lookup(code)
	var problem struct{ Code errcode.Code }
	if got.Status != entry.HTTPStatus || json.Unmarshal([]byte(got.Body), &problem) != nil || problem.Code != code {
		t.Fatalf("%s: got %+v, want %d %s", what, got, entry.HTTPStatus, code)
	}
}

func urls(requests []headless.Request) []string {
	out := make([]string, 0, len(requests))
	for _, request := range requests {
		out = append(out, request.Method+" "+request.URL)
	}
	return out
}

// openStream starts reading an NDJSON stream in the page as the web client does and keeps its lines in
// window.__stream.
func openStream(path string) string {
	encoded, _ := json.Marshal(path)
	return `(() => {
  const state = window.__stream = {status: 0, lines: [], done: false, error: ""};
  fetch(` + string(encoded) + `, {headers: {"Accept": "application/x-ndjson", "X-Codename-Client": "web"}}).then(async (r) => {
    state.status = r.status;
    const reader = r.body.getReader();
    const decoder = new TextDecoder();
    let pending = "";
    for (;;) {
      const {value, done} = await reader.read();
      if (done) break;
      pending += decoder.decode(value, {stream: true});
      let end;
      while ((end = pending.indexOf("\n")) >= 0) {
        state.lines.push(pending.slice(0, end));
        pending = pending.slice(end + 1);
      }
    }
    state.done = true;
  }).catch((e) => { state.error = String(e); state.done = true; });
})()`
}

type stream struct {
	Status int      `json:"status"`
	Lines  []string `json:"lines"`
	Done   bool     `json:"done"`
	Error  string   `json:"error"`
}

func (s stream) String() string {
	return strings.Join([]string{http.StatusText(s.Status), strings.Join(s.Lines, " | "), s.Error}, " / ")
}

func streamState(t *testing.T, page *headless.Page) stream {
	t.Helper()
	var state stream
	page.Evaluate(t, "window.__stream", &state)
	return state
}
