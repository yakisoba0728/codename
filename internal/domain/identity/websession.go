package identity

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// The web UI carries the human session token in an HttpOnly __Host- cookie
// (ruling web-ui-v02 R-1). The cookie value appends a tag that binds the token
// to the management origin that issued it, and the session is stored under a
// lookup MAC bound to the web transport and that origin. The token taken out
// of a cookie is therefore no bearer credential, and once the origin changes
// neither the cookie nor the session authenticates again (SEC-REQ-028). The
// session otherwise shares the store, expiry and revocation of a bearer
// session.
//
// The CSRF token is derived from the same token and origin. It is bound to the
// session, needs no storage, stays the same for the session's lifetime and
// changes when the session is rotated. A reloaded page reads it back from
// getSession, which only a same-origin script can call and read.

const webSessionSeparator = "."

// webSessionBinding keys a session's store lookup to the web transport on
// origin. An empty origin binds nothing and finds no session.
func webSessionBinding(origin string) ([][]byte, error) {
	if origin == "" {
		return nil, errcode.AUTH001
	}
	return [][]byte{[]byte("web"), []byte(origin)}, nil
}

// FinishWebLogin is FinishLogin for the web transport on origin.
func (s *Service) FinishWebLogin(ctx context.Context, challengeToken secretvalue.Value, factor Factor, evidence secretvalue.Value, origin string) (IssuedSession, error) {
	binding, err := webSessionBinding(origin)
	if err != nil {
		return IssuedSession{}, errcode.New(errcode.PLATFORM001, err)
	}
	return s.finishLogin(ctx, challengeToken, factor, evidence, binding)
}

// AuthenticateWebSession is AuthenticateSession for a token opened from a web
// cookie on origin. It finds only sessions FinishWebLogin issued on origin.
func (s *Service) AuthenticateWebSession(ctx context.Context, token secretvalue.Value, origin string) (ports.HumanSession, error) {
	binding, err := webSessionBinding(origin)
	if err != nil {
		return ports.HumanSession{}, rejectedCredential("malformed")
	}
	return s.authenticateSession(ctx, token, binding)
}

// RevokeWebSession is RevokeSession for a token opened from a web cookie on
// origin.
func (s *Service) RevokeWebSession(ctx context.Context, token secretvalue.Value, origin string) error {
	binding, err := webSessionBinding(origin)
	if err != nil {
		return s.reject(ctx, "logout", model.SubjectID{}, err)
	}
	return s.revokeSession(ctx, token, binding)
}

// webBinding keys a purpose to one session token and one origin. The token
// enters through its store lookup MAC, which already validates its format.
func (s *Service) webBinding(purpose string, token secretvalue.Value, origin string) (work.Digest, error) {
	if origin == "" {
		return work.Digest{}, errcode.AUTH001
	}
	lookup, err := s.credentialMAC(sessionPrefix, token)
	if err != nil {
		return work.Digest{}, errcode.AUTH001
	}
	return s.mac(purpose, []byte(origin), lookup[:]), nil
}

// WebSessionCookie returns the cookie value that carries a session token for
// the web transport issued on origin.
func (s *Service) WebSessionCookie(token secretvalue.Value, origin string) (string, error) {
	tag, err := s.webBinding("web-session", token, origin)
	if err != nil {
		return "", err
	}
	var value string
	err = token.Reveal(func(raw []byte) error {
		value = string(raw) + webSessionSeparator + base64.RawURLEncoding.EncodeToString(tag[:])
		return nil
	})
	return value, err
}

// OpenWebSession returns the session token a cookie value carries when the
// value was issued on origin. Any other value is E-AUTH-001. The caller
// destroys the returned token.
func (s *Service) OpenWebSession(cookie, origin string) (secretvalue.Value, error) {
	text, encoded, ok := strings.Cut(cookie, webSessionSeparator)
	if !ok || !strings.HasPrefix(text, sessionPrefix) {
		return secretvalue.Value{}, rejectedCredential("malformed")
	}
	presented, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(presented) != len(work.Digest{}) {
		return secretvalue.Value{}, rejectedCredential("malformed")
	}
	token := secretvalue.New([]byte(text))
	tag, err := s.webBinding("web-session", token, origin)
	if err != nil || subtle.ConstantTimeCompare(tag[:], presented) != 1 {
		token.Destroy()
		return secretvalue.Value{}, rejectedCredential("invalid")
	}
	return token, nil
}

// WebCSRFToken returns the CSRF token bound to a web session on origin.
func (s *Service) WebCSRFToken(token secretvalue.Value, origin string) (string, error) {
	value, err := s.webBinding("web-csrf", token, origin)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

// CheckWebCSRF compares a presented X-CSRF-Token with the session's token. A
// missing or different token is E-AUTH-002: the session is valid but the
// request did not come from the page that holds it.
func (s *Service) CheckWebCSRF(token secretvalue.Value, origin, presented string) error {
	want, err := s.WebCSRFToken(token, origin)
	if err != nil {
		return err
	}
	if presented == "" || subtle.ConstantTimeCompare([]byte(want), []byte(presented)) != 1 {
		return errcode.AUTH002
	}
	return nil
}
