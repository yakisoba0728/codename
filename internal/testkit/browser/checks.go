//go:build integration

package browser

import (
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// RequireClean fails the test for anything the page reported that a rendered value or the shipped bundle must never
// cause: a Content Security Policy or Trusted Types violation (from the page's own listener or the browser's security
// log), an uncaught exception, a dialog, or a canary call. expected excuses reports a test provokes on purpose.
func (p *Page) RequireClean(t testing.TB, what string, expected ...func(Report) bool) {
	t.Helper()
	for _, call := range p.Canaries() {
		t.Errorf("%s: a payload ran and called the canary with %q", what, call)
	}
	for _, report := range p.Reports() {
		switch {
		case report.Kind != "violation" && report.Kind != "log:security" && report.Kind != "exception" &&
			report.Kind != "dialog" && report.Kind != "setup":
		case slices.ContainsFunc(expected, func(excuse func(Report) bool) bool { return excuse(report) }):
		default:
			t.Errorf("%s: %s", what, report)
		}
	}
}

// FramingRefused excuses the browser's report that it refused to frame a management page.
func FramingRefused(report Report) bool {
	return report.Kind == "log:security" && strings.Contains(report.Text, "frame-ancestors 'none'")
}

var noncePattern = regexp.MustCompile(`'nonce-([A-Za-z0-9+/_-]+={0,2})'`)

// PolicyNonces returns the nonces a Content-Security-Policy value names, in order.
func PolicyNonces(policy string) []string {
	var nonces []string
	for _, match := range noncePattern.FindAllStringSubmatch(policy, -1) {
		nonces = append(nonces, match[1])
	}
	return nonces
}

// NonceBits is the size of a nonce in bits, or 0 if it is not base64.
func NonceBits(nonce string) int {
	for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.StdEncoding, base64.RawURLEncoding, base64.URLEncoding} {
		if raw, err := encoding.DecodeString(nonce); err == nil {
			return len(raw) * 8
		}
	}
	return 0
}

// IndexPolicy are the directives every index.html answer must carry (ruling web-ui-v02 R-2, revised style-src).
var IndexPolicy = []string{"default-src 'none'", "'strict-dynamic'", "img-src 'self'", "font-src 'self'", "connect-src 'self'",
	"base-uri 'none'", "form-action 'self'", "frame-ancestors 'none'", "object-src 'none'", "require-trusted-types-for 'script'"}

// IndexHeaders are the other headers of every index.html answer (R-2).
var IndexHeaders = map[string]string{"X-Frame-Options": "DENY", "X-Content-Type-Options": "nosniff",
	"Referrer-Policy": "no-referrer", "Cross-Origin-Opener-Policy": "same-origin", "Cross-Origin-Resource-Policy": "same-origin",
	"Cache-Control": "no-store"}

// RequireIndexAnswer checks one index.html answer as the browser received it and returns its nonce: the script and
// style nonces are one fresh value of at least 128 bits, next to the R-2 directives and headers.
func RequireIndexAnswer(t testing.TB, answer Request) string {
	t.Helper()
	policy := answer.Received.Get("Content-Security-Policy")
	nonces := PolicyNonces(policy)
	if answer.Status != 200 || len(nonces) != 2 || nonces[0] != nonces[1] || NonceBits(nonces[0]) < 128 {
		t.Fatalf("index.html answer %d with policy %q: want one script and style nonce of at least 128 bits", answer.Status, policy)
	}
	for _, directive := range IndexPolicy {
		if !strings.Contains(policy, directive) {
			t.Errorf("index.html policy lacks %q: %q", directive, policy)
		}
	}
	for name, want := range IndexHeaders {
		if got := answer.Received.Get(name); !strings.EqualFold(got, want) {
			t.Errorf("index.html %s = %q, want %q", name, got, want)
		}
	}
	return nonces[0]
}

// SameOrigin reports whether raw is a URL of origin.
func SameOrigin(raw, origin string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme+"://"+parsed.Host == origin
}

// RequireAttackRefused checks what a page of another origin got out of an Attack against the management origin:
//   - its script read nothing (no status, no byte) from any answer;
//   - every request to the management API was refused (401 or 403), or never sent because its preflight was refused;
//   - every framed management page was blocked by its policy and loaded nothing of the bundle.
//
// It returns how many of the requests carried the victim's cookie, so a caller can show the attack had it.
func RequireAttackRefused(t testing.TB, page *Page, attack Attack, results map[string]AttemptResult) (withCookie int) {
	t.Helper()
	for name, result := range results {
		if result.Read() {
			t.Errorf("the other origin read %s: %+v", name, result)
		}
	}
	framed := 0
	for _, request := range page.Requests() {
		if !SameOrigin(request.URL, attack.Target) {
			continue
		}
		if strings.Contains(request.Sent.Get("Cookie"), "codename-session") {
			withCookie++
		}
		if requireAttemptRefused(t, strings.TrimPrefix(request.URL, attack.Target), request) {
			framed++
		}
	}
	if framed != len(attack.Frames) {
		t.Errorf("%d framed management pages requested, want %d", framed, len(attack.Frames))
	}
	refused := 0
	for _, report := range page.Reports() {
		if FramingRefused(report) {
			refused++
		}
	}
	if refused < len(attack.Frames) {
		t.Errorf("the browser reported %d framing refusals, want %d", refused, len(attack.Frames))
	}
	return withCookie
}

// requireAttemptRefused checks one request a page of another origin made to the management origin, and reports
// whether it was a framed page.
func requireAttemptRefused(t testing.TB, path string, request Request) (framed bool) {
	t.Helper()
	switch {
	case request.Type == "Preflight" || request.Method == "OPTIONS":
		// A preflight carries no credential and is never granted.
		if request.Status >= 200 && request.Status < 300 {
			t.Errorf("preflight %s granted: %d", path, request.Status)
		}
	case request.Type == "Document" && request.Method == "GET":
		if request.Failed != "net::ERR_BLOCKED_BY_RESPONSE" {
			t.Errorf("framed %s was not blocked by its response: %d %q %q", path, request.Status, request.Failed, request.Blocked)
		}
		return true
	case strings.HasPrefix(path, "/assets/"):
		t.Errorf("a framed management page loaded %s", path)
	case request.Status == 0 && strings.Contains(request.Blocked, "Preflight"):
		// Its preflight was refused, so the browser never sent it.
	case request.Status != 401 && request.Status != 403:
		t.Errorf("%s %s from the other origin answered %d (%s %s), want a refusal", request.Method, path,
			request.Status, request.Failed, request.Blocked)
	}
	return false
}

// RequireOwnOrigin fails the test for any request the page made outside origin, or to a path of origin other than the
// index, the bundle's assets and the API: a rendered value never makes the browser fetch anything. Full Chrome, unlike
// the headless shell, asks for the site icon on its own, so /favicon.ico is the browser's request, not the page's.
func RequireOwnOrigin(t testing.TB, page *Page, origin string) {
	t.Helper()
	for _, request := range page.Requests() {
		path, own := strings.CutPrefix(request.URL, origin)
		switch {
		case !own || !SameOrigin(request.URL, origin):
			t.Errorf("the page requested %s %s outside %s", request.Method, request.URL, origin)
		case path == "/" || path == "/favicon.ico" || strings.HasPrefix(path, "/#") || strings.HasPrefix(path, "/assets/") ||
			strings.HasPrefix(path, "/api/"):
		default:
			t.Errorf("the page requested %s %s", request.Method, request.URL)
		}
	}
}

// APIRequests returns the page's requests to the API of origin.
func APIRequests(page *Page, origin string) []Request {
	var requests []Request
	for _, request := range page.Requests() {
		if strings.HasPrefix(request.URL, origin+"/api/") {
			requests = append(requests, request)
		}
	}
	return requests
}

// Documents returns the page's document requests for url, in order.
func (p *Page) Documents(url string) []Request {
	var found []Request
	for _, request := range p.Requests() {
		if request.Type == "Document" && request.URL == url {
			found = append(found, request)
		}
	}
	return found
}

// LastRequest returns the page's latest request to url other than a preflight.
func (p *Page) LastRequest(t testing.TB, url string) Request {
	t.Helper()
	var last *Request
	for _, request := range p.Requests() {
		if request.URL == url && request.Method != "OPTIONS" {
			last = &request
		}
	}
	if last == nil {
		t.Fatalf("the page made no request to %s", url)
	}
	return *last
}
