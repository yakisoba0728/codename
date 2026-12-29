//go:build integration

package postgres_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit/oidc"
	"github.com/codename-dev/codename/internal/testkit/passkey"
	"github.com/codename-dev/codename/internal/transport/egress/oidclogin"
)

type oidcLab struct {
	*passkeyLab
	idp    *oidc.Provider
	client *oidclogin.Client
}

func (l *oidcLab) settings(t *testing.T, session ports.HumanSession) identity.OIDCSettings {
	t.Helper()
	v, err := l.service.OIDCSettings(l.store.WithSession(l.request(t), session), session)
	require(t, err)
	return v
}

func (l *oidcLab) configure(t *testing.T, session ports.HumanSession, change identity.OIDCChange, secret secretvalue.Value) {
	t.Helper()
	proof := l.proof(t, session, "configureOIDC", work.ID(session.Subject), change)
	ctx := l.store.WithSession(l.request(t), session)
	require(t, l.service.ConfigureOIDC(ctx, session, l.client, change, l.password, secret, proof))
}

func (l *oidcLab) callback(t *testing.T) identity.OIDCCallback {
	t.Helper()
	start, err := l.service.StartOIDCLogin(l.request(t), l.client)
	require(t, err)
	state, code := l.idp.Authorize(t, start.AuthorizationURL, passkeyOrigin+"/")
	value := secretvalue.New([]byte(code))
	t.Cleanup(value.Destroy)
	return identity.OIDCCallback{Browser: start.Browser, State: state, Code: value, Issuer: oidc.Issuer}
}

func (l *oidcLab) signIn(t *testing.T, link bool) identity.IssuedSession {
	t.Helper()
	input := l.callback(t)
	challenge, err := l.service.ExchangeOIDCCode(l.request(t), l.client, input)
	require(t, err)
	defer challenge.Token.Destroy()
	if challenge.PasswordRequired != link {
		t.Fatal("incorrect local password requirement")
	}
	_, err = l.service.ExchangeOIDCCode(l.request(t), l.client, input)
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.FinishWebLogin(l.request(t), challenge.Token, identity.TOTP, l.code(t), passkeyOrigin)
	expectCode(t, err, errcode.AUTH001)
	var password secretvalue.Value
	if link {
		_, err = l.service.FinishOIDCLogin(l.request(t), input.Browser, challenge.Token, password, l.code(t))
		expectCode(t, err, errcode.AUTH001)
		password = l.password
	}
	issued, err := l.service.FinishOIDCLogin(l.request(t), input.Browser, challenge.Token, password, l.code(t))
	require(t, err)
	t.Cleanup(issued.Token.Destroy)
	_, err = l.service.FinishOIDCLogin(l.request(t), input.Browser, challenge.Token, password, l.code(t))
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.AuthenticateWebSession(l.request(t), issued.Token, passkeyOrigin)
	require(t, err)
	_, err = l.service.AuthenticateSession(l.request(t), issued.Token)
	expectCode(t, err, errcode.AUTH001)
	return issued
}

func newOIDCLab(t *testing.T, key string) *oidcLab {
	t.Helper()
	fixture := oidc.New(t, key)
	l := &oidcLab{passkeyLab: newPasskeyLab(t), idp: fixture, client: oidclogin.New(fixture)}
	l.ctx = identity.WithLoginPath(l.ctx, identity.LoginPath{Origin: passkeyOrigin, Profile: "local", Termination: "local", Peer: netip.MustParseAddr("127.0.0.1")})
	return l
}

func TestOIDCMembershipRevocation(t *testing.T) {
	l := newOIDCLab(t, "")
	session := l.login(t, true).Session
	l.configure(t, session, identity.OIDCChange{Generation: 1, Issuer: oidc.Issuer, ClientID: oidc.ClientID,
		Mappings: []identity.OIDCBinding{{Account: apiAccount, Subject: oidc.Subject}}}, secretvalue.Value{})
	current := l.signIn(t, true)
	input := l.callback(t)
	pending, err := l.service.ExchangeOIDCCode(l.request(t), l.client, input)
	require(t, err)
	defer pending.Token.Destroy()
	// Local role changes are authoritative even when the signed assertion
	// says "admin". An ordinary member cannot manage the provider.
	_, err = l.admin.Exec(l.ctx, "UPDATE codename.memberships SET role='member' WHERE user_id=$1", work.ID(session.Subject).String())
	require(t, err)
	_, err = l.service.OIDCSettings(l.store.WithSession(l.request(t), current.Session), current.Session)
	expectCode(t, err, errcode.AUTH002)
	_, err = l.admin.Exec(l.ctx, "UPDATE codename.memberships SET revoked_at=now() WHERE user_id=$1", work.ID(session.Subject).String())
	require(t, err)
	_, err = l.service.FinishOIDCLogin(l.request(t), input.Browser, pending.Token, secretvalue.Value{}, l.code(t))
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.ExchangeOIDCCode(l.request(t), l.client, l.callback(t))
	expectCode(t, err, errcode.AUTH001)
}

func TestOIDCLogin(t *testing.T) {
	const key = "synthetic client secret+/"
	l := newOIDCLab(t, key)
	fixture := l.idp
	device := passkey.New(t)
	registration := l.register(t, device, "Existing passkey")
	browser := l.login(t, true)
	bearer := l.login(t, false)
	pending, err := l.service.BeginLogin(l.request(t), apiAccount, l.password)
	require(t, err)
	defer pending.Token.Destroy()
	settings := l.settings(t, browser.Session)
	if settings.Generation != 1 || settings.Available || !settings.Configurable {
		t.Fatal("unexpected initial OIDC settings")
	}
	digest := sha256.Sum256([]byte(key))
	input := identity.OIDCChange{Generation: settings.Generation, Issuer: oidc.Issuer, ClientID: oidc.ClientID, Confidential: true,
		ClientSecretSHA256: hex.EncodeToString(digest[:]), Mappings: []identity.OIDCBinding{{Account: apiAccount, Subject: oidc.Subject}}}
	secret := secretvalue.New([]byte(key))
	defer secret.Destroy()
	l.configure(t, browser.Session, input, secret)
	_, err = l.service.AuthenticateWebSession(l.request(t), browser.Token, passkeyOrigin)
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.AuthenticateSession(l.request(t), bearer.Token)
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.FinishLogin(l.request(t), pending.Token, identity.TOTP, l.code(t))
	expectCode(t, err, errcode.AUTH001)
	var protected bool
	require(t, l.admin.QueryRow(l.ctx, `SELECT octet_length(client_secret_ciphertext)>$1 AND
  position(convert_to($2::text,'UTF8') in client_secret_ciphertext)=0 FROM codename.oidc_settings`, len(key), key).Scan(&protected))
	if !protected {
		t.Fatal("client credential was not sealed")
	}
	fixture.Claims["sub"] = "unmapped"
	_, err = l.service.ExchangeOIDCCode(l.request(t), l.client, l.callback(t))
	expectCode(t, err, errcode.AUTH001)
	delete(fixture.Claims, "sub")
	loggedIn := l.signIn(t, true)
	if loggedIn.Session.Subject != browser.Session.Subject {
		t.Fatal("wrong local account")
	}
	l.use(t, loggedIn.Session, device, registration.UserHandle)
	l.disablePassword(t, loggedIn)
	l.checkEmergency(t)
}

func (l *oidcLab) disablePassword(t *testing.T, issued identity.IssuedSession) {
	t.Helper()
	settings := l.settings(t, issued.Session)
	if !settings.Available || len(settings.Mappings) != 1 || !settings.Mappings[0].Linked || !settings.Mappings[0].Active ||
		!settings.Confidential || settings.EmergencyAccount != apiAccount {
		t.Fatal("mapping was not confirmed")
	}
	inflight := l.callback(t)
	input := identity.OIDCChange{Generation: settings.Generation, Issuer: oidc.Issuer, ClientID: oidc.ClientID, Confidential: true,
		PasswordDisabled: true, Mappings: []identity.OIDCBinding{{Account: apiAccount, LinkID: settings.Mappings[0].ID.String()}}}
	l.configure(t, issued.Session, input, secretvalue.Value{})
	_, err := l.service.ExchangeOIDCCode(l.request(t), l.client, inflight)
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.AuthenticateWebSession(l.request(t), issued.Token, passkeyOrigin)
	expectCode(t, err, errcode.AUTH001)
	current := l.signIn(t, false)
	if !l.settings(t, current.Session).PasswordDisabled {
		t.Fatal("password policy did not persist")
	}
	// The same URL after a move is still a different relying-party epoch.
	// Old policy and pending exchanges stay blocked. Local emergency MFA
	// must remain available to replace that policy without discovery.
	pending := l.callback(t)
	_, err = l.admin.Exec(l.ctx, "UPDATE codename.installations SET management_origin='https://moved.example.test:7400'")
	require(t, err)
	_, err = l.admin.Exec(l.ctx, "UPDATE codename.installations SET management_origin=$1", passkeyOrigin)
	require(t, err)
	_, err = l.service.ExchangeOIDCCode(l.request(t), l.client, pending)
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.StartOIDCLogin(l.request(t), l.client)
	expectCode(t, err, errcode.AUTH001)
	_, err = l.service.AuthenticateWebSession(l.request(t), current.Token, passkeyOrigin)
	expectCode(t, err, errcode.AUTH001)
}

func (l *oidcLab) checkEmergency(t *testing.T) {
	t.Helper()
	external := func(ctx context.Context) context.Context {
		return identity.WithLoginPath(ctx, identity.LoginPath{Origin: passkeyOrigin, Profile: "local", Termination: "local", Peer: netip.MustParseAddr("203.0.113.4")})
	}
	_, err := l.service.BeginLogin(external(l.request(t)), apiAccount, l.password)
	expectCode(t, err, errcode.AUTH001)
	local, err := l.service.BeginLogin(l.request(t), apiAccount, l.password)
	require(t, err)
	defer local.Token.Destroy()
	_, err = l.service.FinishLogin(external(l.request(t)), local.Token, identity.TOTP, l.code(t))
	expectCode(t, err, errcode.AUTH001)
	emergency, err := l.service.FinishWebLogin(l.request(t), local.Token, identity.TOTP, l.code(t), passkeyOrigin)
	require(t, err)
	defer emergency.Token.Destroy()
	settings := l.settings(t, emergency.Session)
	if settings.LatestEmergency.IsZero() {
		t.Fatal("no durable emergency notification")
	}
	alert, err := l.store.Access(l.store.WithSession(l.request(t), emergency.Session))
	require(t, err)
	anonymous, err := l.store.Access(l.request(t))
	require(t, err)
	if !alert.LatestEmergency.Equal(settings.LatestEmergency) || !anonymous.LatestEmergency.IsZero() {
		t.Fatal("emergency notification not scoped to an administrator")
	}
	var notices, events int
	require(t, l.admin.QueryRow(l.ctx, `SELECT (SELECT count(*) FROM codename.oidc_emergency_notices),
 (SELECT count(*) FROM codename.installation_audit WHERE action='emergencyLogin')`).Scan(&notices, &events))
	if notices != 1 || events != 1 {
		t.Fatalf("emergency notices %d and events %d", notices, events)
	}
	l.configure(t, emergency.Session, identity.OIDCChange{Generation: settings.Generation, Mappings: []identity.OIDCBinding{}}, secretvalue.Value{})
	status, err := l.service.OIDCStatus(l.request(t))
	require(t, err)
	if status.Available || status.PasswordDisabled {
		t.Fatal("OIDC settings were not cleared")
	}
	l.login(t, false)
}
