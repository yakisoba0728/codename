package identity_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

const testIssuer = "https://id.example.test/tenant"

type fakeProvider struct {
	req       identity.OIDCRequest
	subject   string
	exchanges atomic.Int32
	exchange  func()
	failure   bool
}

func (*fakeProvider) ValidIssuer(value string) bool { return value == testIssuer }
func (p *fakeProvider) AuthorizationURL(_ context.Context, req identity.OIDCRequest) (string, error) {
	p.req = req
	return req.Issuer + "/authorize", nil
}
func (p *fakeProvider) Exchange(_ context.Context, req identity.OIDCRequest, issuer string, code, secret secretvalue.Value) (string, error) {
	p.exchanges.Add(1)
	if req != p.req || issuer != testIssuer || p.failure {
		return "", errors.New("synthetic provider secret must not be returned")
	}
	if p.exchange != nil {
		p.exchange()
	}
	return p.subject, nil
}

type oidcFixture struct {
	*fixture
	path     identity.LoginPath
	provider *fakeProvider
	input    identity.OIDCChange
}

func oidcSetup(t *testing.T, enable bool) *oidcFixture {
	t.Helper()
	f := &oidcFixture{fixture: newPasskeyFixture(t),
		path:     identity.LoginPath{Origin: webOrigin, Profile: "lan", Termination: "local", Peer: netip.MustParseAddr("192.168.40.10")},
		provider: &fakeProvider{subject: "Owner-Exact"},
		input:    identity.OIDCChange{Generation: 1, Issuer: testIssuer, ClientID: "console", Mappings: []identity.OIDCBinding{{Account: "owner", Subject: "Owner-Exact"}}}}
	f.ctx = identity.WithLoginPath(f.ctx, f.path)
	if enable {
		session := f.webLogin(t).Session
		proof := f.proof(t, session, f.passkeyIntent(t, "configureOIDC", work.ID(f.subject), f.input))
		check(t, f.svc.ConfigureOIDC(f.ctx, session, f.provider, f.input, f.password, secretvalue.Value{}, proof), nil)
	}
	return f
}

func (f *oidcFixture) start(t *testing.T) identity.OIDCCallback {
	t.Helper()
	redirect := must(f.svc.StartOIDCLogin(f.ctx, f.provider))(t)
	req := f.provider.req
	if len(req.State) != 43 || len(req.Nonce) != 43 || len(req.Verifier) != 43 || req.RedirectURL != webOrigin+"/" ||
		req.State == req.Verifier || req.Nonce == req.Verifier || strings.Contains(redirect.AuthorizationURL, redirect.Browser) {
		t.Fatal("bad browser-bound challenge")
	}
	return identity.OIDCCallback{State: req.State, Browser: redirect.Browser, Issuer: testIssuer, Code: secret(t, "synthetic authorization code")}
}

func TestOIDCSettingsRequireCurrentAdminAndBoundLocalProof(t *testing.T) {
	f := oidcSetup(t, false)
	issued := f.webLogin(t)
	session := issued.Session
	input := f.input
	input.Confidential = true
	key := []byte("short synthetic test secret")
	sum := sha256.Sum256(key)
	input.ClientSecretSHA256 = hex.EncodeToString(sum[:])
	intent := f.passkeyIntent(t, "configureOIDC", work.ID(session.Subject), input)
	_, _, err := f.svc.BeginPasskeyStepUp(f.ctx, session, intent, webOrigin)
	check(t, err, errcode.AUTH002)
	proof := f.proof(t, session, intent)
	password, credential := f.password, secret(t, string(key))
	save := func(ctx context.Context, in identity.OIDCChange) error {
		return f.svc.ConfigureOIDC(ctx, session, f.provider, in, password, credential, proof)
	}
	forged := input
	forged.PasswordDisabled = true
	check(t, save(f.ctx, forged), errcode.AUTH003)
	forged = input
	forged.Generation++
	check(t, save(f.ctx, forged), errcode.RES002)
	public := f.path
	public.Peer = netip.MustParseAddr("203.0.113.4")
	check(t, save(identity.WithLoginPath(f.ctx, public), input), errcode.AUTH002)
	password = secret(t, "wrong password only")
	check(t, save(f.ctx, input), errcode.AUTH001)
	password = f.password
	credential = secret(t, "different secret")
	check(t, save(f.ctx, input), errcode.REQ006)
	credential = secret(t, string(key))
	f.store.rows.failAudit = true
	check(t, save(f.ctx, input), errAudit)
	if f.store.rows.policy.Issuer != "" {
		t.Fatal("settings survived a failed audit")
	}
	f.store.rows.failAudit = false
	check(t, save(f.ctx, input), nil)
	if bytes.Contains(f.store.rows.policy.SealedSecret, key) || len(f.store.rows.policy.SealedSecret) <= len(key) {
		t.Fatal("client key persisted in clear")
	}
	_, err = f.svc.AuthenticateWebSession(f.ctx, issued.Token, webOrigin)
	check(t, err, errcode.AUTH001)
	current := f.webLogin(t).Session
	settings := must(f.svc.OIDCSettings(f.ctx, current))(t)
	raw := must(json.Marshal(settings))(t)
	if !settings.Configurable || !settings.Confidential || settings.Generation != 2 || bytes.Contains(raw, key) || bytes.Contains(raw, []byte(f.provider.subject)) {
		t.Fatal("unsafe or incomplete settings")
	}
}

func TestOIDCMappingValidationAndLockoutPrevention(t *testing.T) {
	f := oidcSetup(t, false)
	session := f.webLogin(t).Session
	for _, bad := range []func(*identity.OIDCChange){
		func(v *identity.OIDCChange) { v.PasswordDisabled = true },
		func(v *identity.OIDCChange) { v.Issuer = "https://untrusted.example.test" },
		func(v *identity.OIDCChange) {
			v.Mappings = []identity.OIDCBinding{{Account: "missing", Subject: "sub"}}
		},
		func(v *identity.OIDCChange) {
			v.Mappings = []identity.OIDCBinding{{Account: "owner", Subject: "sub", LinkID: work.ID{2}.String()}}
		},
		func(v *identity.OIDCChange) {
			v.Mappings = []identity.OIDCBinding{{Account: "owner", Subject: "bad\nsub"}}
		},
		func(v *identity.OIDCChange) {
			v.Mappings = []identity.OIDCBinding{{Account: "owner", Subject: "sub"}, {Account: "owner", Subject: "other"}}
		},
	} {
		input := f.input
		bad(&input)
		proof := f.proof(t, session, f.passkeyIntent(t, "configureOIDC", work.ID(f.subject), input))
		check(t, f.svc.ConfigureOIDC(f.ctx, session, f.provider, input, f.password, secretvalue.Value{}, proof), errcode.REQ006)
	}
	if f.store.rows.policy.Issuer != "" {
		t.Fatal("invalid settings accepted")
	}
}

func TestOIDCStateConsumption(t *testing.T) {
	f := oidcSetup(t, true)
	input := f.start(t)
	other := input
	other.Browser = strings.Repeat("A", 43)
	_, err := f.svc.ExchangeOIDCCode(f.ctx, f.provider, other)
	check(t, err, errcode.AUTH001)
	if f.provider.exchanges.Load() != 0 {
		t.Fatal("unbound callback reached provider")
	}
	f.provider.failure = true
	_, err = f.svc.ExchangeOIDCCode(f.ctx, f.provider, input)
	check(t, err, errcode.AUTH001)
	f.provider.failure = false
	_, err = f.svc.ExchangeOIDCCode(f.ctx, f.provider, input)
	check(t, err, errcode.AUTH001)
	if f.provider.exchanges.Load() != 1 {
		t.Fatal("state replay after failed exchange")
	}
	input = f.start(t)
	f.clock.Advance(5 * time.Minute)
	_, err = f.svc.ExchangeOIDCCode(f.ctx, f.provider, input)
	check(t, err, errcode.AUTH001)
	if f.provider.exchanges.Load() != 1 {
		t.Fatal("expired state reached provider")
	}
	input = f.start(t)
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			login, err := f.svc.ExchangeOIDCCode(f.ctx, f.provider, input)
			if err == nil {
				won.Add(1)
				login.Token.Destroy()
			} else if !errors.Is(err, errcode.AUTH001) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || f.provider.exchanges.Load() != 2 {
		t.Fatal("state was not consumed exactly once")
	}
}

func TestOIDCChangesDuringExchangeAndRevocation(t *testing.T) {
	f := oidcSetup(t, true)
	f.provider.subject = "owner-exact"
	_, err := f.svc.ExchangeOIDCCode(f.ctx, f.provider, f.start(t))
	check(t, err, errcode.AUTH001)
	f.provider.subject = "Owner-Exact"
	f.provider.exchange = func() { f.store.rows.policy.Generation++ }
	_, err = f.svc.ExchangeOIDCCode(f.ctx, f.provider, f.start(t))
	check(t, err, errcode.AUTH001)
	f.provider.exchange = nil
	input := f.start(t)
	challenge := must(f.svc.ExchangeOIDCCode(f.ctx, f.provider, input))(t)
	defer challenge.Token.Destroy()
	if !challenge.PasswordRequired {
		t.Fatal("mapping did not require owner reauthentication")
	}
	finish := func(browser string, pass, totp secretvalue.Value) error {
		issued, err := f.svc.FinishOIDCLogin(f.ctx, browser, challenge.Token, pass, totp)
		issued.Token.Destroy()
		return err
	}
	check(t, finish(strings.Repeat("B", 43), f.password, f.code(t)), errcode.AUTH001)
	check(t, finish(input.Browser, secretvalue.Value{}, f.code(t)), errcode.AUTH001)
	check(t, finish(input.Browser, f.password, secret(t, "invalid")), errcode.AUTH003)
	if f.store.rows.links[0].Linked {
		t.Fatal("failed MFA confirmed mapping")
	}
	f.store.rows.notMember = true
	check(t, finish(input.Browser, f.password, f.code(t)), errcode.AUTH001)
	f.store.rows.notMember = false
	f.store.rows.user.Disabled = true
	check(t, finish(input.Browser, f.password, f.code(t)), errcode.AUTH001)
	f.store.rows.user.Disabled = false
	f.clock.Advance(5 * time.Minute)
	check(t, finish(input.Browser, f.password, f.code(t)), errcode.AUTH001)
}

func TestOIDCEmergencyPathAndNoticeRollback(t *testing.T) {
	f := oidcSetup(t, true)
	f.store.rows.policy.PasswordDisabled = true
	f.store.rows.policy.Current = false
	f.store.rows.policy.EmergencyAdmin = model.SubjectID{7}
	_, err := f.svc.BeginLogin(f.ctx, "owner", f.password)
	check(t, err, errcode.AUTH001)
	f.store.rows.policy.EmergencyAdmin = f.subject
	token := f.beginLogin(t)
	for _, mutate := range []func(*identity.LoginPath){
		func(p *identity.LoginPath) { p.Peer = netip.MustParseAddr("203.0.113.3") },
		func(p *identity.LoginPath) { p.Termination = "edge" },
		func(p *identity.LoginPath) { p.Profile = "public" },
		func(p *identity.LoginPath) { p.Origin = "https://other.example.test" },
	} {
		path := f.path
		mutate(&path)
		_, err = f.svc.FinishLogin(identity.WithLoginPath(f.ctx, path), token, identity.TOTP, f.code(t))
		check(t, err, errcode.AUTH001)
	}
	_, err = f.svc.FinishLogin(f.ctx, token, identity.RecoveryCode, f.recovery[0])
	check(t, err, errcode.AUTH003)
	f.store.rows.failNotice = true
	_, err = f.svc.FinishLogin(f.ctx, token, identity.TOTP, f.code(t))
	check(t, err, errAudit)
	f.store.rows.failNotice = false
	f.store.rows.failAudit = true
	_, err = f.svc.FinishLogin(f.ctx, token, identity.TOTP, f.code(t))
	check(t, err, errAudit)
	f.store.rows.failAudit = false
	if len(f.store.rows.sessions) != 0 || f.store.rows.notices != 0 {
		t.Fatal("failed emergency login was committed")
	}
	f.clock.Advance(time.Minute)
	issued := must(f.svc.FinishLogin(f.ctx, token, identity.TOTP, f.code(t)))(t)
	defer issued.Token.Destroy()
	if f.store.rows.notices != 1 {
		t.Fatal("notice missing")
	}
}
