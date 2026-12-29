package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

type OIDCRedirect struct {
	Issuer, AuthorizationURL, Browser string
	ExpiresAt                         time.Time
}

type OIDCChallenge struct {
	Login
	PasswordRequired bool
}

type OIDCCallback struct {
	State, Browser, Issuer string
	Code                   secretvalue.Value
}

func oidcRandom() string {
	var raw [secretSize]byte
	rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func oidcRandomValid(value string) bool {
	if len(value) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == secretSize
}

// Only keyed digests go into the state table. The verifier and nonce are
// independently bound to both high-entropy halves and the management origin.
func (s *Service) oidcRequest(p OIDCPolicy, state, browser string) (OIDCRequest, OIDCState) {
	origin := []byte(p.Origin)
	a, b := []byte(state), []byte(browser)
	nonce := s.mac("oidc-nonce", origin, a, b)
	verifier := s.mac("oidc-verifier", origin, a, b)
	return OIDCRequest{Issuer: p.Issuer, ClientID: p.ClientID, RedirectURL: p.Origin + "/", Confidential: len(p.SealedSecret) > 0, State: state,
			Nonce: base64.RawURLEncoding.EncodeToString(nonce[:]), Verifier: base64.RawURLEncoding.EncodeToString(verifier[:])},
		OIDCState{StateMAC: s.mac("oidc-state", origin, a), BrowserMAC: s.mac("oidc-browser", origin, b)}
}

func (s *Service) oidcAllowed(ctx context.Context, action string) bool {
	peer := sourceKey(loginPath(ctx).Peer)
	return s.oidcAttempts.allow(s.clock.Now,
		attemptRule{s.mac("attempt-oidc-peer", []byte(action), peer), sourceAttempts},
		attemptRule{s.mac("attempt-oidc-global", []byte(action)), globalAttempts})
}

func currentOIDC(ctx context.Context, rows Rows, generation int64) (OIDCPolicy, error) {
	p, err := rows.OIDCPolicy(ctx, false)
	if err != nil {
		return OIDCPolicy{}, err
	}
	if p.Issuer == "" || !p.Current || !loginPath(ctx).private(p) || generation != 0 && p.Generation != generation {
		return OIDCPolicy{}, errcode.AUTH001
	}
	return p, nil
}

func (s *Service) StartOIDCLogin(ctx context.Context, provider OIDCProvider) (OIDCRedirect, error) {
	const action = "startOIDCLogin"
	if !s.oidcAllowed(ctx, action) {
		return OIDCRedirect{}, s.sampleThrottle(ctx, action, model.SubjectID{}, errcode.AUTH004)
	}
	var p OIDCPolicy
	err := s.store.InIdentityTx(ctx, s.installation, func(ctx context.Context, rows Rows) error {
		var err error
		p, err = currentOIDC(ctx, rows, 0)
		return err
	})
	if err != nil {
		return OIDCRedirect{}, s.reject(ctx, action, model.SubjectID{}, err)
	}
	browser := oidcRandom()
	req, state := s.oidcRequest(p, oidcRandom(), browser)
	if provider == nil {
		return OIDCRedirect{}, errcode.RES001
	}
	address, err := provider.AuthorizationURL(ctx, req)
	if err != nil || address == "" {
		return OIDCRedirect{}, s.reject(ctx, action, model.SubjectID{}, errcode.AUTH001)
	}
	// No provider I/O while holding any identity lock.
	err = s.mutate(ctx, action, model.SubjectID{}, func(ctx context.Context, rows Rows) (model.SubjectID, error) {
		if _, err := currentOIDC(ctx, rows, p.Generation); err != nil {
			return model.SubjectID{}, err
		}
		now := s.clock.Now()
		state.ExpiresAt = now.Add(challengeTTL)
		return model.SubjectID{}, rows.SaveOIDCState(ctx, state, now)
	})
	if err != nil {
		return OIDCRedirect{}, err
	}
	return OIDCRedirect{Issuer: p.Issuer, AuthorizationURL: address, Browser: browser, ExpiresAt: state.ExpiresAt}, nil
}

func (s *Service) ExchangeOIDCCode(ctx context.Context, provider OIDCProvider, input OIDCCallback) (OIDCChallenge, error) {
	const action = "exchangeOIDCCode"
	if !s.oidcAllowed(ctx, action) {
		return OIDCChallenge{}, s.sampleThrottle(ctx, action, model.SubjectID{}, errcode.AUTH004)
	}
	if provider == nil || !oidcRandomValid(input.State) || !oidcRandomValid(input.Browser) {
		return OIDCChallenge{}, s.reject(ctx, action, model.SubjectID{}, errcode.AUTH001)
	}
	p, deadline, err := s.consumeOIDCState(ctx, input)
	if err != nil {
		return OIDCChallenge{}, s.reject(ctx, action, model.SubjectID{}, err)
	}
	req, _ := s.oidcRequest(p, input.State, input.Browser)
	secret, err := s.openOIDCSecret(p)
	if err != nil {
		return OIDCChallenge{}, s.reject(ctx, action, model.SubjectID{}, err)
	}
	defer secret.Destroy()
	subject, err := provider.Exchange(ctx, req, input.Issuer, input.Code, secret)
	if err != nil || !validOIDCIdentifier(subject) || !deadline.After(s.clock.Now()) {
		return OIDCChallenge{}, s.reject(ctx, action, model.SubjectID{}, errcode.AUTH001)
	}
	return s.oidcChallenge(ctx, p, input.Browser, subject, deadline)
}

// Consume in a separate transaction BEFORE the first outbound call. A bad
// code, failed discovery, timeout or failed subsequent audit cannot replay it.
func (s *Service) consumeOIDCState(ctx context.Context, input OIDCCallback) (OIDCPolicy, time.Time, error) {
	var p OIDCPolicy
	var deadline time.Time
	err := s.store.InIdentityTx(ctx, s.installation, func(ctx context.Context, rows Rows) error {
		var err error
		p, err = currentOIDC(ctx, rows, 0)
		if err != nil {
			return err
		}
		_, state := s.oidcRequest(p, input.State, input.Browser)
		deadline, err = rows.TakeOIDCState(ctx, state, s.clock.Now())
		if err != nil {
			return err
		}
		if !deadline.After(s.clock.Now()) {
			return errcode.AUTH001
		}
		return nil
	})
	return p, deadline, err
}

func (s *Service) oidcChallenge(ctx context.Context, p OIDCPolicy, browser, subject string, deadline time.Time) (OIDCChallenge, error) {
	id, err := s.newID()
	if err != nil {
		return OIDCChallenge{}, err
	}
	token, mac := s.credential(loginPrefix, []byte("oidc"), []byte(p.Origin), []byte(browser))
	challenge := LoginChallenge{ID: model.ChallengeID(id), MAC: mac}
	var passwordRequired bool
	err = s.mutate(ctx, "exchangeOIDCCode", model.SubjectID{}, func(ctx context.Context, rows Rows) (model.SubjectID, error) {
		if _, err := currentOIDC(ctx, rows, p.Generation); err != nil {
			return model.SubjectID{}, err
		}
		link, err := rows.OIDCSubject(ctx, s.mac("oidc-subject", []byte(p.Issuer), []byte(subject)))
		if err != nil {
			return model.SubjectID{}, err
		}
		if link.ID == (work.ID{}) || !deadline.After(s.clock.Now()) {
			return model.SubjectID{}, errcode.AUTH001
		}
		user, err := rows.User(ctx, link.UserID)
		if err != nil {
			return model.SubjectID{}, err
		}
		if err := oidcMember(ctx, rows, user); err != nil {
			return model.SubjectID{}, err
		}
		challenge.UserID, challenge.Generation = user.ID, user.CredentialGeneration
		passwordRequired = !link.Linked
		return user.ID, s.saveLogin(ctx, rows, &challenge)
	})
	if err != nil {
		token.Destroy()
		return OIDCChallenge{}, err
	}
	return OIDCChallenge{Login: Login{Token: token, ExpiresAt: challenge.ExpiresAt}, PasswordRequired: passwordRequired}, nil
}

func oidcMember(ctx context.Context, rows Rows, user User) error {
	if !active(user, user.CredentialGeneration) || len(user.TOTPCiphertext) == 0 {
		return errcode.AUTH001
	}
	member, err := rows.OIDCMember(ctx, user.ID)
	if err != nil {
		return err
	}
	if !member {
		return errcode.AUTH001
	}
	return nil
}

func (s *Service) FinishOIDCLogin(ctx context.Context, browser string, challenge, password, totp secretvalue.Value) (IssuedSession, error) {
	const action = "finishOIDCLogin"
	path := loginPath(ctx)
	binding, err := webSessionBinding(path.Origin)
	if err != nil || !oidcRandomValid(browser) {
		return IssuedSession{}, s.reject(ctx, action, model.SubjectID{}, errcode.AUTH001)
	}
	mac, err := s.credentialMAC(loginPrefix, challenge, []byte("oidc"), []byte(path.Origin), []byte(browser))
	if err != nil {
		return IssuedSession{}, s.reject(ctx, action, model.SubjectID{}, err)
	}
	return s.issueSession(ctx, action, binding, func(ctx context.Context, rows Rows, session *Session) error {
		if _, err := currentOIDC(ctx, rows, 0); err != nil {
			return err
		}
		return s.completeBoundLogin(ctx, rows, session, mac, TOTP, totp, func(user User) error {
			if err := oidcMember(ctx, rows, user); err != nil {
				return err
			}
			link, err := rows.LockOIDCLink(ctx, user.ID)
			if err != nil {
				return err
			}
			if link.ID == (work.ID{}) {
				return errcode.AUTH001
			}
			if link.Linked {
				return nil
			}
			if err := s.checkPassword(ctx, s.passwordWork, user, password); err != nil {
				return err
			}
			return rows.ConfirmOIDCLink(ctx, link.ID)
		})
	})
}
