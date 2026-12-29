package rest

import (
	"context"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

// Web UI cookie sessions (ruling web-ui-v02 R-1, R-4; 03 §3.5).
//
//   - finishLogin with sessionTransport: cookie sets the __Host- cookie on a
//     same-origin request from the management origin and returns only the
//     session-bound CSRF token.
//   - Operations that list HumanCookie accept the cookie in place of a
//     human bearer token. Every cookie request needs Sec-Fetch-Site:
//     same-origin and X-Codename-Client: web; a state change also needs the
//     management Origin and the CSRF token.
//   - A cookie with Authorization, or a second cookie of the same name, is
//     E-AUTH-001. Fetch metadata, Origin and CSRF failures are E-AUTH-002.
//   - Bearer requests are unchanged. A web session is stored bound to the
//     cookie transport and the management origin, so its token is no bearer
//     credential and a bearer session cannot travel in the cookie.
const (
	sessionCookieName  = "__Host-codename-session"
	sessionCookieAttrs = "; Path=/; Secure; HttpOnly; SameSite=Strict"
	csrfHeader         = "X-CSRF-Token"
	webClientHeader    = "X-Codename-Client"
	humanCookieScheme  = "HumanCookie"
	humanBearerScheme  = "HumanBearer"
)

type webSessionKey struct{}
type loginRequestKey struct{}

type loginRequest struct {
	listener surface
	header   http.Header
}

// webSessionOrigin returns the management origin of the web session the request
// authenticated with, or "" for a bearer request. finishLogin sets it for the
// cookie transport before the session exists.
func webSessionOrigin(ctx context.Context) string {
	origin, _ := ctx.Value(webSessionKey{}).(string)
	return origin
}

func withWebOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, webSessionKey{}, origin)
}

// acceptsScheme reports whether an operation lists the security scheme.
func acceptsScheme(contract *openapi3.Operation, scheme string) bool {
	if contract == nil || contract.Security == nil {
		return false
	}
	for _, requirement := range *contract.Security {
		if _, ok := requirement[scheme]; ok {
			return true
		}
	}
	return false
}

// sessionCookieValues returns every value of the session cookie in the
// request, including ones net/http would drop as malformed, so a second copy
// cannot hide behind a parsing difference.
func sessionCookieValues(header http.Header) []string {
	return namedCookieValues(header, sessionCookieName)
}

func namedCookieValues(header http.Header, key string) []string {
	var values []string
	for _, line := range header.Values("Cookie") {
		for part := range strings.SplitSeq(line, ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			if strings.TrimSpace(name) == key {
				values = append(values, value)
			}
		}
	}
	return values
}

func singleHeader(header http.Header, name, want string) bool {
	values := header.Values(name)
	return len(values) == 1 && values[0] == want
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// checkWebRequest holds a cookie request to the browser same-origin shape.
// A cross-origin page cannot send the custom client header without a CORS
// preflight, which the API never grants, and browsers mark every fetch with
// Sec-Fetch-Site. A state change also needs the management Origin: fetch
// always sends it on POST.
func (s *strictServer) checkWebRequest(r *http.Request) error {
	if !singleHeader(r.Header, "Sec-Fetch-Site", "same-origin") || !singleHeader(r.Header, webClientHeader, "web") {
		return errcode.AUTH002
	}
	if !safeMethod(r.Method) && (s.config.ManagementOrigin == "" || !singleHeader(r.Header, "Origin", s.config.ManagementOrigin)) {
		return errcode.AUTH002
	}
	return nil
}

// requestCredential returns the credential a request presents: the bearer
// token, or the session token carried by the web cookie. A cookie credential
// marks the returned context with the web session's origin.
func (s *strictServer) requestCredential(ctx context.Context, listener surface, op operation, r *http.Request) (context.Context, secretvalue.Value, error) {
	cookies := sessionCookieValues(r.Header)
	switch {
	case len(cookies) == 0 && cookieOnlySettings(op.id):
		return ctx, secretvalue.Value{}, errcode.AUTH001
	case len(cookies) == 0:
		token, err := bearer(r.Header)
		return ctx, token, err
	case len(cookies) > 1 || len(r.Header.Values("Authorization")) != 0:
		// Two credentials, or two copies of one, leave no single session to act for.
		return ctx, secretvalue.Value{}, errcode.AUTH001
	case listener != management || s.deps.Identity == nil || !acceptsScheme(op.route.Operation, humanCookieScheme):
		return ctx, secretvalue.Value{}, errcode.AUTH001
	}
	if err := s.checkWebRequest(r); err != nil {
		return ctx, secretvalue.Value{}, err
	}
	service := s.deps.Identity.service
	token, err := service.OpenWebSession(cookies[0], s.config.ManagementOrigin)
	if err != nil {
		return ctx, secretvalue.Value{}, err
	}
	if !safeMethod(r.Method) {
		if err := service.CheckWebCSRF(token, s.config.ManagementOrigin, csrfValue(r.Header)); err != nil {
			token.Destroy()
			return ctx, secretvalue.Value{}, err
		}
	}
	return withWebOrigin(ctx, s.config.ManagementOrigin), token, nil
}

func csrfValue(header http.Header) string {
	values := header.Values(csrfHeader)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

// repeatCredential reads the credential again for a check that repeats while
// a stream is open. The headers are the ones the stream was opened with, and
// origin is the web session's origin, or "" for a bearer stream.
func (s *strictServer) repeatCredential(ctx context.Context, origin string, header http.Header) (context.Context, secretvalue.Value, error) {
	if origin == "" {
		token, err := bearer(header)
		return ctx, token, err
	}
	cookies := sessionCookieValues(header)
	if len(cookies) != 1 || s.deps.Identity == nil {
		return ctx, secretvalue.Value{}, errcode.AUTH001
	}
	token, err := s.deps.Identity.service.OpenWebSession(cookies[0], origin)
	return withWebOrigin(ctx, origin), token, err
}

// checkWebLogin admits finishLogin's cookie transport only on a same-origin
// request from the management origin.
func (s *strictServer) checkWebLogin(ctx context.Context) error {
	request, ok := ctx.Value(loginRequestKey{}).(loginRequest)
	if !ok || request.listener != management || s.config.ManagementOrigin == "" ||
		!singleHeader(request.header, "Origin", s.config.ManagementOrigin) ||
		!singleHeader(request.header, "Sec-Fetch-Site", "same-origin") ||
		!singleHeader(request.header, webClientHeader, "web") {
		return errcode.AUTH002
	}
	return nil
}

// issueWebSession moves a freshly issued session token from the finishLogin
// body into the cookie and puts the session's CSRF token in its place.
func (s *strictServer) issueWebSession(response *server.FinishLogin200JSONResponse) error {
	if s.deps.Identity == nil || response.Body.SessionToken == nil {
		return errcode.PLATFORM001
	}
	token := secretvalue.New([]byte(*response.Body.SessionToken))
	defer token.Destroy()
	response.Body.SessionToken = nil
	service := s.deps.Identity.service
	cookie, err := service.WebSessionCookie(token, s.config.ManagementOrigin)
	if err != nil {
		return errcode.New(errcode.PLATFORM001, err)
	}
	csrf, err := service.WebCSRFToken(token, s.config.ManagementOrigin)
	if err != nil {
		return errcode.New(errcode.PLATFORM001, err)
	}
	response.Body.CsrfToken = &csrf
	response.Headers.SetCookie = new(sessionCookieName + "=" + cookie + sessionCookieAttrs)
	return nil
}

// clearedSessionCookie removes the session cookie from the browser.
func clearedSessionCookie() *string {
	return new(sessionCookieName + "=; Max-Age=0" + sessionCookieAttrs)
}

// webCSRFToken returns the CSRF token of the web session that authenticated
// the request, or nil for a bearer request.
func (s *strictServer) webCSRFToken(ctx context.Context) (*string, error) {
	origin := webSessionOrigin(ctx)
	if origin == "" || s.deps.Identity == nil {
		return nil, nil
	}
	csrf, err := s.deps.Identity.service.WebCSRFToken(authSession(ctx).token, origin)
	if err != nil {
		return nil, err
	}
	return &csrf, nil
}
