//go:build linux && integration

package e2e

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	headless "github.com/codename-dev/codename/internal/testkit/browser"
)

// webAccount is the owner the browser signs in as.
const webAccount = "web-owner@example.test"

// hostileValues are what an application, an agent or a server's manager can make the control plane store and the web
// UI show: each would run a script, load a resource or restyle the page if it were rendered as markup or used as a
// URL. One that ran calls the page canary; an element one made carries data-canary or a handler. shows is the part
// that must read on screen once the value is rendered as text.
var hostileValues = []struct{ value, shows string }{
	{`<img src=x onerror="__codenameCanary('img')" data-canary>`, `onerror="__codenameCanary('img')"`},
	{`<script>__codenameCanary('script')</script>`, `<script>__codenameCanary('script')</script>`},
	{`"><svg onload="__codenameCanary('svg')" data-canary></svg>`, `<svg onload="__codenameCanary('svg')"`},
	{`<iframe srcdoc="<script>parent.__codenameCanary('srcdoc')</script>" data-canary></iframe>`, `parent.__codenameCanary('srcdoc')`},
	{`<a href="javascript:__codenameCanary('href')" data-canary>open</a>`, `href="javascript:__codenameCanary('href')"`},
	{`javascript:__codenameCanary('url')`, `javascript:__codenameCanary('url')`},
	{`https://attacker.example/pixel.png"><img src="https://attacker.example/i.png" data-canary>`, `https://attacker.example/pixel.png`},
	{`data:text/html,<script>__codenameCanary('data')</script>`, `data:text/html,<script>`},
	{`<style>@import url(https://attacker.example/x.css)</style><link rel=stylesheet href=https://attacker.example/y.css data-canary>`,
		`@import url(https://attacker.example/x.css)`},
	{`{{constructor.constructor('__codenameCanary("template")')()}}`, `{{constructor.constructor(`},
	{"\x1b[31m<b data-canary>ansi</b>\u202e", `<b data-canary>ansi</b>`},
}

func hostile(i int) string { return hostileValues[i].value }

// TestWebUIBrowser is the end-to-end browser check of the web UI on the real control plane (ruling web-ui-v02 R-6
// items 5, 6 and 7): the API role of cmd/codename-server on PostgreSQL serves the embedded bundle on its management
// origin, and a real headless Chrome signs in through the screens. It needs the PostgreSQL lab and a native Chrome
// (CODENAME_TEST_BROWSER); the e2e-web suite of scripts/lab/suite.py provides both.
func TestWebUIBrowser(t *testing.T) {
	executable := headless.Executable(t)
	started := time.Now()
	dir := t.TempDir()
	require(t, os.Chmod(dir, 0o700))
	plane, ready := startControlPlane(t, t.Context(), dir)
	api := newManagementClient(t, ready)
	logs := &apiLogs{}
	env := maps.Clone(ready.Env)

	// SEC-REQ-028: the web UI comes on the management listener; starting the API opens no other port, and that one
	// listener is what getAccess reports, on loopback in the default (local) install.
	listening := tcpListeners(t)
	stop := runAPIRole(t, env, logs)
	requireOneListener(t, listening, ready.Origin)
	if reply := api.bootstrap(t, http.MethodGet, "/", "", nil); reply.status == http.StatusOK ||
		strings.HasPrefix(reply.header.Get("Content-Type"), "text/html") {
		t.Fatalf("the bootstrap socket serves the web UI: %d %q", reply.status, reply.header.Get("Content-Type"))
	}

	owner := api.approveOwner(t, ready.SetupToken, webAccount)
	require(t, plane.owner())
	var subject, session string
	require(t, plane.admin.QueryRow(plane.ctx, `SELECT u.id::text, s.id::text FROM codename.users u JOIN codename.human_sessions s
ON s.user_id=u.id WHERE u.account_name=$1 AND s.revoked_at IS NULL ORDER BY s.authenticated_at DESC LIMIT 1`, webAccount).
		Scan(&subject, &session))
	requireAccessListener(t, bearerAccess(t, api, owner.session), ready.Origin)
	seed, err := plane.seedTenant(plane.org, subject, session, "web", 1)
	require(t, err)
	plantHostileValues(t, plane, seed)

	managementCertificate := readCertificate(t, ready.CA)
	pair, attackerCertificate := headless.SelfSigned(t)
	messages := headless.LoadMessages(t, headless.RepositoryRoot(t), "en")
	b := headless.Launch(t, executable, headless.Options{Trusted: []*x509.Certificate{managementCertificate, attackerCertificate}})
	origin := ready.Origin
	t.Logf("control plane ready after %s", time.Since(started).Round(time.Millisecond))

	t.Run("index nonce is fresh per answer", func(t *testing.T) {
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
			var scripts []string
			page.Evaluate(t, `[...document.scripts].map((s) => s.nonce)`, &scripts)
			if len(scripts) == 0 || slices.ContainsFunc(scripts, func(s string) bool { return s != nonce }) {
				t.Fatalf("scripts of the loaded page carry nonces %q, want %q", scripts, nonce)
			}
			page.Wait(t, "heading", messages.Get(t, "login.title"))
		}
		page.RequireClean(t, "login screen")
		headless.RequireOwnOrigin(t, page, origin)
	})

	t.Run("setup guide is static and calls no API", func(t *testing.T) {
		page := b.NewContext(t).NewPage(t)
		page.Goto(t, origin+"/#/setup")
		page.Wait(t, "heading", messages.Get(t, "screen.setup"))
		page.WaitText(t, "codename-server init")
		headless.Quiet(t)
		if calls := headless.APIRequests(page, origin); len(calls) != 0 {
			t.Fatalf("the setup guide called the API: %v", requestURLs(calls))
		}
		page.RequireClean(t, "setup guide")
		headless.RequireOwnOrigin(t, page, origin)
	})

	victim := b.NewContext(t)
	signIn := victim.NewPage(t)
	signIn.Goto(t, origin+"/")
	uiLogin(t, signIn, messages, webAccount, owner.password, func(page *headless.Page) {
		page.Fill(t, messages.Get(t, "login.totp"), owner.totp.code(t))
	})
	cookie := requireCookie(t, victim)
	runSecrets.keep("web session", []byte(cookie))

	t.Run("exposure indicator shows getAccess in the local profile", func(t *testing.T) {
		requireExposure(t, signIn, messages, false)
	})

	t.Run("hostile values render as inert text", func(t *testing.T) {
		org, project, environment := seed.Org, seed.Project, seed.Environment
		appRoute := "/orgs/" + org + "/projects/" + project + "/envs/" + environment + "/apps/"
		for _, screen := range []struct {
			name, route string
			shows       []string
		}{
			{"projects", "/orgs/" + org + "/projects", []string{"rc-outside"}},
			{"environment", "/orgs/" + org + "/projects/" + project + "/envs/" + environment, []string{"web-app", "web-served"}},
			{"app with a hostile source URL", appRoute + seed.App.ID, []string{hostileValues[5].shows}},
			{"app with a hostile image", appRoute + seed.Served.ID, []string{hostileValues[6].shows}},
			{"server with hostile labels", "/orgs/" + org + "/servers/" + seed.App.Server,
				[]string{hostileValues[0].shows, hostileValues[2].shows, `<b onclick=`}},
			{"logs", appRoute + seed.App.ID + "/logs", shownAll()},
			{"operation", "/operations/" + seed.App.Operation, []string{hostileValues[1].shows}},
		} {
			t.Run(screen.name, func(t *testing.T) {
				page := victim.NewPage(t)
				page.Goto(t, origin+"/#"+screen.route)
				for _, text := range screen.shows {
					if !page.Shows(t, text, 20*time.Second) {
						// Go on: what ran or what a value made says why it did not show as text.
						t.Errorf("%s never showed %q as text", screen.name, text)
					}
				}
				headless.Quiet(t)
				requireInert(t, page, origin, screen.name)
			})
		}
	})

	t.Run("other origins change nothing, read nothing and cannot frame", func(t *testing.T) {
		appAPI := appPath(seed, seed.App)
		attack := headless.Attack{Target: origin,
			Writes: map[string]string{"planCreateProject": orgPath(seed) + "/projects/plan"},
			Reads:  map[string]string{"getAccess": "/api/v1/access", "listOrganizations": "/api/v1/organizations", "getApp": appAPI},
			Streams: map[string]string{"getAppLogs follow": appAPI + "/logs?follow=true",
				"streamOperation": "/api/v1/operations/" + seed.App.Operation + "/stream"},
			Frames: map[string]string{"index": "/", "setup guide": "/#/setup", "projects": "/#/orgs/" + seed.Org + "/projects"}}
		attacker := startAttacker(t, pair, attack)
		before := tenantCounts(t, plane, seed.Org, subject)
		for _, run := range []struct {
			name, origin string
			cookie       bool
		}{
			{"cross-site", "https://localhost:" + attacker, false},
			{"same-site", "https://127.0.0.1:" + attacker, true},
		} {
			t.Run(run.name, func(t *testing.T) {
				page := victim.NewPage(t)
				results := attack.Run(t, page, run.origin+"/attack")
				withCookie := headless.RequireAttackRefused(t, page, attack, results)
				if run.cookie != (withCookie > 0) {
					t.Errorf("%d attack requests carried the session cookie; want some: %v", withCookie, run.cookie)
				}
				if calls := page.Canaries(); len(calls) != 0 {
					t.Errorf("canary called: %q", calls)
				}
			})
		}
		if after := tenantCounts(t, plane, seed.Org, subject); after != before {
			t.Fatalf("the attacks changed state: %v, then %v", before, after)
		}
		requireSession(t, signIn, http.StatusOK)
	})

	t.Run("cookie requests without CSRF or with a second credential are refused", func(t *testing.T) {
		for _, token := range []string{"", "forged-" + strings.ToLower(rand.Text())} {
			headers := map[string]string{"Content-Type": "application/json", "X-Codename-Client": "web"}
			if token != "" {
				headers["X-CSRF-Token"] = token
			}
			requireRefusal(t, "logout with CSRF token "+strconv.Quote(token), signIn.Fetch(t, "/api/v1/auth/logout",
				map[string]any{"method": "POST", "headers": headers, "body": "{}"}), http.StatusForbidden, "E-AUTH-002")
		}
		requireRefusal(t, "cookie and bearer together", signIn.Fetch(t, "/api/v1/auth/session", map[string]any{
			"headers": map[string]string{"X-Codename-Client": "web", "Authorization": "Bearer " + owner.session}}),
			http.StatusUnauthorized, "E-AUTH-001")
		sent := signIn.LastRequest(t, origin+"/api/v1/auth/session")
		if !strings.Contains(sent.Sent.Get("Cookie"), cookie) || sent.Sent.Get("Authorization") == "" {
			t.Fatal("the browser did not send both credentials")
		}
		// A browser keeps one __Host- cookie per name, so the second copy comes over HTTP as a planted cookie would.
		reply := api.call(t, http.MethodGet, "/api/v1/auth/session", "", nil, map[string]string{
			"Accept": "application/json", "Sec-Fetch-Site": "same-origin", "X-Codename-Client": "web",
			"Cookie": sessionCookie + "=" + cookie + "; " + sessionCookie + "=" + cookie})
		refused(t, reply, http.StatusUnauthorized, "E-AUTH-001")
		requireSession(t, signIn, http.StatusOK)
	})

	t.Run("an open log stream ends revoked when another tab signs out", func(t *testing.T) {
		follow := victim.NewPage(t)
		follow.CaptureStreams()
		follow.Goto(t, origin+"/#/orgs/"+seed.Org+"/projects/"+seed.Project+"/envs/"+seed.Environment+"/apps/"+seed.App.ID+"/logs")
		follow.WaitText(t, hostileValues[0].shows)
		follow.Click(t, "switch", messages.Get(t, "logs.follow"))
		follow.WaitText(t, messages.Get(t, "logs.streamLive"))
		stream := followRequest(t, follow, origin)
		if stream.Sent.Get("Sec-Fetch-Site") != "same-origin" || !strings.Contains(stream.Sent.Get("Cookie"), cookie) ||
			stream.MIME != "application/x-ndjson" {
			t.Fatalf("the follow stream was not a cookie NDJSON read: %q %q", stream.Sent.Get("Sec-Fetch-Site"), stream.MIME)
		}

		other := victim.NewPage(t)
		other.Goto(t, origin+"/#/orgs/"+seed.Org+"/projects")
		requireExposure(t, other, messages, false)
		other.Click(t, "button", messages.Get(t, "app.signOut"))
		other.Wait(t, "heading", messages.Get(t, "login.title"))

		follow.WaitText(t, messages.Get(t, "logs.revokedTitle"))
		follow.Eventually(t, "the stream to carry its revoked end", 10*time.Second, func() (bool, string) {
			body := string(followRequest(t, follow, origin).Body)
			return strings.Contains(body, `"reason":"revoked"`), body
		})
		if slices.ContainsFunc(victim.Cookies(t), func(c headless.Cookie) bool { return c.Name == sessionCookie }) {
			t.Fatal("signing out left the session cookie in the jar")
		}
		requireSession(t, follow, http.StatusUnauthorized)
		follow.RequireClean(t, "followed logs")
		other.RequireClean(t, "signed-out tab")
	})

	// The public profile: the indicator follows getAccess, and the login warns before MFA.
	stop()
	_, err = plane.admin.Exec(plane.ctx, "UPDATE codename.installations SET access_profile='public', issuance_locked=false WHERE id=$1",
		plane.installation.String())
	require(t, err)
	listening = tcpListeners(t)
	stop = runAPIRole(t, env, logs)
	requireOneListener(t, listening, origin)
	requireAccessListener(t, bearerAccess(t, api, owner.session), origin)

	t.Run("exposure indicator shows getAccess in the public profile", func(t *testing.T) {
		page := victim.NewPage(t)
		page.Goto(t, origin+"/")
		uiLogin(t, page, messages, webAccount, owner.password, func(page *headless.Page) {
			page.WaitText(t, messages.Get(t, "login.publicWarning"))
			page.Fill(t, messages.Get(t, "login.recoveryCode"), owner.recoveryCodes[0])
		})
		requireExposure(t, page, messages, true)
		page.RequireClean(t, "public profile")
	})
	earlier := requireCookie(t, victim)
	runSecrets.keep("web session", []byte(earlier))
	live := tenantCounts(t, plane, seed.Org, subject).LiveSessions

	// SEC-REQ-028: the management origin moves to another port. The browser sends the cookie to every port of the
	// host, and the server refuses it there although the store still holds the session: the cookie is bound to the
	// origin it was issued on. (No origin change procedure exists yet; this changes the installation row as one would.)
	stop()
	moved := reserveLoopback(t)
	_, err = plane.admin.Exec(plane.ctx, "UPDATE codename.installations SET management_origin=$2 WHERE id=$1",
		plane.installation.String(), "https://"+moved)
	require(t, err)
	env["CODENAME_MANAGEMENT_ADDRESS"] = moved
	listening = tcpListeners(t)
	runAPIRole(t, env, logs)
	movedOrigin := "https://" + moved
	requireOneListener(t, listening, movedOrigin)
	if now := tenantCounts(t, plane, seed.Org, subject).LiveSessions; now != live {
		t.Fatalf("moving the origin changed the live sessions from %d to %d", live, now)
	}

	t.Run("an earlier session is refused after the management origin changes", func(t *testing.T) {
		page := victim.NewPage(t)
		page.Goto(t, movedOrigin+"/")
		page.Wait(t, "heading", messages.Get(t, "login.title"))
		probe := page.LastRequest(t, movedOrigin+"/api/v1/auth/session")
		if !strings.Contains(probe.Sent.Get("Cookie"), earlier) || probe.Status != http.StatusUnauthorized {
			t.Fatalf("the earlier cookie on the moved origin: %d", probe.Status)
		}
		requireRefusal(t, "the earlier session on the moved origin", page.Fetch(t, "/api/v1/auth/session",
			map[string]any{"headers": map[string]string{"X-Codename-Client": "web"}}), http.StatusUnauthorized, "E-AUTH-001")
		uiLogin(t, page, messages, webAccount, owner.password, func(page *headless.Page) {
			page.Fill(t, messages.Get(t, "login.recoveryCode"), owner.recoveryCodes[1])
		})
		requireExposure(t, page, messages, true)
		var access accessStatus
		requireJSON(t, page.Fetch(t, "/api/v1/access", map[string]any{"headers": map[string]string{"X-Codename-Client": "web"}}), &access)
		requireAccessListener(t, access, movedOrigin)
		page.RequireClean(t, "moved origin")
	})
	t.Logf("web UI browser check took %s", time.Since(started).Round(time.Millisecond))
}

// sessionCookie is the cookie of the web session (ruling R-1).
const sessionCookie = "__Host-codename-session"

// plantHostileValues stores the hostile values where the web UI shows stored text: log lines of the seeded
// application and its operation, a server's labels, and the source of two applications.
func plantHostileValues(t *testing.T, plane *controlPlane, seed tenantSeed) {
	t.Helper()
	app := seed.App
	epoch := newWorkID(t).String()
	for i, value := range hostileValues {
		_, err := plane.admin.Exec(plane.ctx, `INSERT INTO codename.logs (org_id,operation_id,agent_id,spool_epoch,spool_offset,
stream_type,application_id,service_id,project_id,environment_id,observed_at,safe_text)
VALUES ($1,$2,$3,$4,$5,'runtime',$6,$7,$8,$9,clock_timestamp(),$10)`,
			seed.Org, app.Operation, app.Agent, epoch, i+1, app.ID, app.Service, app.Project, app.Environment, value.value)
		require(t, err)
	}
	labels, err := json.Marshal(map[string]string{"note": hostile(0), "owner": hostile(2),
		`<b onclick="__codenameCanary('key')">key</b>`: hostile(6)})
	require(t, err)
	_, err = plane.admin.Exec(plane.ctx, "UPDATE codename.servers SET labels=$3::jsonb WHERE org_id=$1 AND id=$2",
		seed.Org, app.Server, string(labels))
	require(t, err)
	for _, entry := range []struct {
		app    seededApp
		source map[string]any
	}{
		{seed.App, map[string]any{"git": map[string]string{"url": hostile(5), "ref": "main"}}},
		{seed.Served, map[string]any{"image": hostile(6)}},
	} {
		spec, err := json.Marshal(map[string]any{"source": entry.source,
			"services":   map[string]any{"web": map[string]string{"type": "web", "availability": "replicated"}},
			"placements": []map[string]any{{"name": "default", "service": "web", "groupRef": entry.app.Group, "replicas": 1}}})
		require(t, err)
		_, err = plane.admin.Exec(plane.ctx, "UPDATE codename.applications SET spec=$3::jsonb WHERE org_id=$1 AND id=$2",
			seed.Org, entry.app.ID, string(spec))
		require(t, err)
	}
}

func shownAll() []string {
	texts := make([]string, 0, len(hostileValues))
	for _, value := range hostileValues {
		texts = append(texts, value.shows)
	}
	return texts
}

// requireInert checks a screen that shows hostile values: nothing ran, no policy was violated, no element came from
// a value, and the page fetched nothing outside the management origin's index, assets and API.
func requireInert(t *testing.T, page *headless.Page, origin, screen string) {
	t.Helper()
	page.RequireClean(t, screen)
	headless.RequireOwnOrigin(t, page, origin)
	var made []string
	page.Evaluate(t, `[...document.querySelectorAll('[data-canary], [onerror], [onload], [onclick], [srcdoc], iframe, object, embed, `+
		`[href^="javascript:" i], [src^="javascript:" i], link[href*="attacker"], img[src*="attacker"]')]`+
		`.map((e) => e.outerHTML.slice(0, 160))`, &made)
	if len(made) != 0 {
		t.Errorf("%s: hostile values became elements: %q", screen, made)
	}
}

// uiLogin signs in through the login screen: account and password, then the MFA step that mfa fills.
func uiLogin(t *testing.T, page *headless.Page, messages headless.Messages, account, password string, mfa func(*headless.Page)) {
	t.Helper()
	page.Wait(t, "heading", messages.Get(t, "login.title"))
	page.Fill(t, messages.Get(t, "login.account"), account)
	page.Fill(t, messages.Get(t, "login.password"), password)
	page.Click(t, "button", messages.Get(t, "login.continue"))
	page.Wait(t, "textbox", messages.Get(t, "login.totp"))
	mfa(page)
	page.Click(t, "button", messages.Get(t, "login.verify"))
	page.Wait(t, "button", messages.Get(t, "app.signOut"))
}

// requireExposure checks the frame's exposure indicator shows exactly what getAccess answers the same session.
func requireExposure(t *testing.T, page *headless.Page, messages headless.Messages, public bool) {
	t.Helper()
	var access struct{ PublicExposure *bool }
	requireJSON(t, page.Fetch(t, "/api/v1/access", map[string]any{"headers": map[string]string{"X-Codename-Client": "web"}}), &access)
	if access.PublicExposure == nil || *access.PublicExposure != public {
		t.Fatalf("getAccess publicExposure = %v, want %v", access.PublicExposure, public)
	}
	want, other := messages.Get(t, "exposure.private"), messages.Get(t, "exposure.public")
	if public {
		want, other = other, want
	}
	// ExposureIndicator keeps the exposure class and data-public for this check.
	var indicator struct{ Public, Text string }
	page.Eventually(t, "the exposure indicator", 20*time.Second, func() (bool, string) {
		page.Evaluate(t, `(() => { const e = document.querySelector(".exposure[data-public]");
  return e ? {public: e.dataset.public, text: e.textContent} : {public: "", text: ""}; })()`, &indicator)
		return indicator.Public == strconv.FormatBool(public), fmt.Sprintf("%+v", indicator)
	})
	if !strings.Contains(indicator.Text, messages.Get(t, "exposure.label")) || !strings.Contains(indicator.Text, want) ||
		strings.Contains(indicator.Text, other) {
		t.Fatalf("exposure indicator reads %q, want %q", indicator.Text, want)
	}
}

// requireCookie checks the jar keeps the web session as a host-only, Secure, HttpOnly, SameSite=Strict session
// cookie of the whole origin and returns its value.
func requireCookie(t *testing.T, c *headless.Context) string {
	t.Helper()
	for _, cookie := range c.Cookies(t) {
		if cookie.Name != sessionCookie {
			continue
		}
		if cookie.Domain != "127.0.0.1" || cookie.Path != "/" || !cookie.Secure || !cookie.HTTPOnly || cookie.SameSite != "Strict" ||
			!cookie.Session {
			t.Fatalf("session cookie kept as domain %q path %q secure %v httpOnly %v sameSite %q session %v", cookie.Domain,
				cookie.Path, cookie.Secure, cookie.HTTPOnly, cookie.SameSite, cookie.Session)
		}
		return cookie.Value
	}
	t.Fatal("no session cookie in the jar")
	return ""
}

func requireSession(t *testing.T, page *headless.Page, status int) {
	t.Helper()
	got := page.Fetch(t, "/api/v1/auth/session", map[string]any{"headers": map[string]string{"X-Codename-Client": "web"}})
	if got.Status != status {
		t.Fatalf("getSession = %d, want %d", got.Status, status)
	}
}

func requireRefusal(t *testing.T, what string, got headless.FetchResult, status int, code string) {
	t.Helper()
	var problem struct{ Code string }
	if got.Status != status || json.Unmarshal([]byte(got.Body), &problem) != nil || problem.Code != code {
		t.Fatalf("%s: got %d %s, want %d %s", what, got.Status, truncated([]byte(got.Body)), status, code)
	}
}

func requireJSON(t *testing.T, got headless.FetchResult, into any) {
	t.Helper()
	if got.Status != http.StatusOK || json.Unmarshal([]byte(got.Body), into) != nil {
		t.Fatalf("fetch: %d %s %s", got.Status, got.Error, truncated([]byte(got.Body)))
	}
}

// followRequest is the page's latest follow read of the application's logs.
func followRequest(t *testing.T, page *headless.Page, origin string) headless.Request {
	t.Helper()
	var last *headless.Request
	for _, request := range page.Requests() {
		if strings.HasPrefix(request.URL, origin+"/api/") && strings.Contains(request.URL, "/logs?") &&
			strings.Contains(request.URL, "follow=true") {
			last = &request
		}
	}
	if last == nil {
		t.Fatal("the page opened no follow stream")
	}
	return *last
}

func requestURLs(requests []headless.Request) []string {
	out := make([]string, 0, len(requests))
	for _, request := range requests {
		out = append(out, request.Method+" "+request.URL)
	}
	return out
}

func readCertificate(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- The test's own CA file.
	require(t, err)
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("management certificate is not PEM")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	require(t, err)
	return certificate
}

// startAttacker serves the attacking page over TLS on a loopback port of this process and returns the port. It is
// reached both as https://localhost (another site) and as https://127.0.0.1 (the same site, another origin).
func startAttacker(t *testing.T, pair tls.Certificate, attack headless.Attack) string {
	t.Helper()
	page := attack.HTML(t)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	require(t, err)
	return port
}

// tenantCounts are the rows an accepted cross-origin write would have changed.
type counts struct{ Projects, Plans, Operations, LiveSessions int }

func tenantCounts(t *testing.T, plane *controlPlane, org, subject string) counts {
	t.Helper()
	var c counts
	require(t, plane.admin.QueryRow(plane.ctx, `SELECT
(SELECT count(*) FROM codename.projects WHERE org_id=$1),
(SELECT count(*) FROM codename.change_plans WHERE org_id=$1),
(SELECT count(*) FROM codename.operations WHERE org_id=$1),
(SELECT count(*) FROM codename.human_sessions WHERE user_id=$2 AND revoked_at IS NULL)`, org, subject).
		Scan(&c.Projects, &c.Plans, &c.Operations, &c.LiveSessions))
	return c
}

// reserveLoopback picks a free loopback port for the management listener to move to.
func reserveLoopback(t *testing.T) string {
	t.Helper()
	reserved, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require(t, err)
	address := reserved.Addr().String()
	require(t, reserved.Close())
	return address
}

// requireOneListener checks that the API role, just started, added exactly one TCP listener to this process: the
// management address origin names, on loopback (the default install exposes no external management port).
func requireOneListener(t *testing.T, before []string, origin string) {
	t.Helper()
	var added []string
	for _, address := range tcpListeners(t) {
		if !slices.Contains(before, address) {
			added = append(added, address)
		}
	}
	want := strings.TrimPrefix(origin, "https://")
	if len(added) != 1 || added[0] != want {
		t.Fatalf("starting the API added listeners %q, want only %s", added, want)
	}
	if host, _, err := net.SplitHostPort(want); err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatalf("the management listener %s is not on loopback", want)
	}
}

// accessStatus is the part of getAccess the listener check compares.
type accessStatus struct {
	ListenAddresses  []string `json:"listenAddresses"`
	ListenPorts      []int    `json:"listenPorts"`
	ManagementOrigin string   `json:"managementOrigin"`
}

func bearerAccess(t *testing.T, api *managementClient, token string) accessStatus {
	t.Helper()
	var access accessStatus
	decode(t, api.call(t, http.MethodGet, "/api/v1/access", token, nil, nil), http.StatusOK, "getAccess", &access)
	return access
}

// requireAccessListener checks getAccess reports the listener the process has and the origin it serves.
func requireAccessListener(t *testing.T, access accessStatus, origin string) {
	t.Helper()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(origin, "https://"))
	require(t, err)
	if !slices.Equal(access.ListenAddresses, []string{host}) || !slices.Equal(access.ListenPorts, []int{mustPort(t, port)}) ||
		access.ManagementOrigin != origin {
		t.Fatalf("getAccess reports %v %v %q; the process listens on %s", access.ListenAddresses, access.ListenPorts,
			access.ManagementOrigin, origin)
	}
	if !slices.Contains(tcpListeners(t), net.JoinHostPort(host, port)) {
		t.Fatalf("the process does not listen on %s", origin)
	}
}

func mustPort(t *testing.T, port string) int {
	t.Helper()
	value, err := strconv.Atoi(port)
	require(t, err)
	return value
}

// tcpListeners are the TCP sockets this process listens on, as host:port, from its file descriptors and the kernel's
// socket tables.
func tcpListeners(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	require(t, err)
	sockets := map[string]bool{}
	for _, entry := range entries {
		link, err := os.Readlink("/proc/self/fd/" + entry.Name())
		if inode, ok := strings.CutPrefix(link, "socket:["); err == nil && ok {
			sockets[strings.TrimSuffix(inode, "]")] = true
		}
	}
	var listening []string
	for _, table := range []string{"/proc/self/net/tcp", "/proc/self/net/tcp6"} {
		data, err := os.ReadFile(table)
		require(t, err)
		for line := range strings.Lines(string(data)) {
			fields := strings.Fields(line)
			// sl local_address rem_address st ... inode; 0A is LISTEN.
			if len(fields) < 10 || fields[3] != "0A" || !sockets[fields[9]] {
				continue
			}
			listening = append(listening, kernelAddress(t, fields[1]))
		}
	}
	slices.Sort(listening)
	return listening
}

// kernelAddress decodes a socket table address: the IP as 32-bit words in host (little-endian) order, then the port.
func kernelAddress(t *testing.T, field string) string {
	t.Helper()
	hexIP, hexPort, ok := strings.Cut(field, ":")
	raw, err := hex.DecodeString(hexIP)
	if !ok || err != nil || len(raw)%4 != 0 {
		t.Fatalf("socket table address %q", field)
	}
	ip := make(net.IP, len(raw))
	for i := 0; i < len(raw); i += 4 {
		binary.BigEndian.PutUint32(ip[i:], binary.LittleEndian.Uint32(raw[i:]))
	}
	port, err := strconv.ParseUint(hexPort, 16, 16)
	require(t, err)
	return net.JoinHostPort(ip.String(), strconv.FormatUint(port, 10))
}
