package identity_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/requestproof"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit/passkey"
)

func newPasskeyFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.store.rows.passkeyOrigin = webOrigin
	f.finish(t, f.begin(t))
	return f
}

func (f *fixture) webLogin(t *testing.T) identity.IssuedSession {
	t.Helper()
	session := must(f.svc.FinishWebLogin(f.ctx, f.beginLogin(t), identity.TOTP, f.code(t), webOrigin))(t)
	t.Cleanup(session.Token.Destroy)
	f.clock.Advance(31 * time.Second)
	return session
}

func (f *fixture) passkeyIntent(t *testing.T, action model.Action, target work.ID, body any) ports.ActionIntent {
	t.Helper()
	raw := must(json.Marshal(body))(t)
	return ports.ActionIntent{Action: action, Digest: must(requestproof.Digest(raw))(t),
		Resource: ports.ScopedResource{Scope: model.ScopeRef{InstallationID: work.ID{1}}, Resource: work.ResourceRef{ID: target}}}
}

func (f *fixture) registration(t *testing.T, session ports.HumanSession, device *passkey.Device, label string) (identity.PasskeyRegistration, identity.RegistrationOptions) {
	t.Helper()
	options := must(f.svc.BeginPasskeyRegistration(f.ctx, session, webOrigin))(t)
	if options.RPID != "manage.example.test" || options.UserName != "owner" || len(options.UserHandle) != 43 ||
		options.TimeoutMS != 120000 || !slices.Contains(options.Algorithms, -7) || options.Challenge == "" {
		t.Fatal("registration options do not match management origin or session")
	}
	result := device.Create(t, webOrigin, options.RPID, options.Challenge)
	return identity.PasskeyRegistration{Label: label, RegistrationID: options.RegistrationID,
		CredentialID: result.CredentialID, ClientDataJSON: result.ClientDataJSON,
		AttestationObject: result.AttestationObject}, options
}

func (f *fixture) register(t *testing.T, session ports.HumanSession, device *passkey.Device, label string) identity.RegistrationOptions {
	t.Helper()
	body, options := f.registration(t, session, device, label)
	proof := f.proof(t, session, f.passkeyIntent(t, "finishPasskeyRegistration", body.RegistrationID, body))
	check(t, f.svc.FinishPasskeyRegistration(f.ctx, session, webOrigin, body, proof), nil)
	return options
}

func (f *fixture) passkeyAction(t *testing.T) (model.TenantScope, ports.ActionIntent) {
	t.Helper()
	scope := f.tenantScope(t, model.SubjectHuman, f.subject)
	return scope, ports.ActionIntent{Action: "applyChangePlan", Digest: work.Digest{8},
		Resource: ports.ScopedResource{Scope: scope.Ref(), Resource: work.ResourceRef{ID: work.ID{9}}}}
}

func assertion(result passkey.Response) identity.PasskeyAssertion {
	return identity.PasskeyAssertion{
		CredentialID: result.CredentialID, ClientDataJSON: result.ClientDataJSON,
		AuthenticatorData: result.AuthenticatorData, Signature: result.Signature, UserHandle: result.UserHandle,
	}
}

func TestPasskeyLifecycle(t *testing.T) {
	f := newPasskeyFixture(t)
	issued := f.webLogin(t)
	device := passkey.New(t)
	body, _ := f.registration(t, issued.Session, device, "Phone")
	intent := f.passkeyIntent(t, "finishPasskeyRegistration", body.RegistrationID, body)
	_, _, err := f.svc.BeginPasskeyStepUp(f.ctx, issued.Session, intent, webOrigin)
	check(t, err, errcode.AUTH002)
	proof := f.proof(t, issued.Session, intent)
	finish := func(input identity.PasskeyRegistration) error {
		return f.svc.FinishPasskeyRegistration(f.ctx, issued.Session, webOrigin, input, proof)
	}
	other := body
	other.Label = "Changed"
	check(t, finish(other), errcode.AUTH003)
	f.store.rows.failAudit = true
	check(t, finish(body), errAudit)
	f.store.rows.failAudit = false
	check(t, finish(body), nil)
	check(t, finish(body), errcode.AUTH001)
	_, err = f.svc.AuthenticateWebSession(f.ctx, issued.Token, webOrigin)
	check(t, err, errcode.AUTH001)
	second := f.webLogin(t)
	options := f.register(t, second.Session, passkey.New(t), "Laptop")
	if !slices.Equal(options.CredentialIDs, []string{device.ID()}) {
		t.Fatal("registration did not exclude an existing credential")
	}
	current := f.webLogin(t)
	keys := must(f.svc.ListPasskeys(f.ctx, current.Session, webOrigin))(t)
	if len(keys) != 2 || keys[0].Label != "Phone" || keys[1].Label != "Laptop" {
		t.Fatal("a key was lost when credentials rotated")
	}
	visible := must(json.Marshal(keys))(t)
	if bytes.Contains(visible, []byte(device.ID())) || bytes.Contains(visible, []byte("Credential")) {
		t.Fatal("list disclosed WebAuthn material")
	}
	remove := f.passkeyIntent(t, "revokePasskey", keys[0].ID, map[string]work.ID{"passkeyId": keys[0].ID})
	proof = f.proof(t, current.Session, remove)
	check(t, f.svc.RevokePasskey(f.ctx, current.Session, webOrigin, keys[1].ID, proof), errcode.AUTH003)
	check(t, f.svc.RevokePasskey(f.ctx, current.Session, webOrigin, keys[0].ID, proof), nil)
	_, err = f.svc.AuthenticateWebSession(f.ctx, current.Token, webOrigin)
	check(t, err, errcode.AUTH001)
	keys = must(f.svc.ListPasskeys(f.ctx, f.webLogin(t).Session, webOrigin))(t)
	if len(keys) != 1 || keys[0].Label != "Laptop" {
		t.Fatal("did not revoke only the selected passkey")
	}
	recovered := must(f.svc.FinishWebLogin(f.ctx, f.beginLogin(t), identity.RecoveryCode, f.recovery[0], webOrigin))(t)
	defer recovered.Token.Destroy()
	if keys := must(f.svc.ListPasskeys(f.ctx, recovered.Session, webOrigin))(t); len(keys) != 0 {
		t.Fatal("a recovered account retained a pre-recovery key")
	}
}

func TestPasskeyProofBoundToSessionActionTargetAndDigest(t *testing.T) {
	f := newPasskeyFixture(t)
	device := passkey.New(t)
	creation := f.register(t, f.webLogin(t).Session, device, "Phone")
	session, other := f.webLogin(t).Session, f.webLogin(t).Session
	scope, intent := f.passkeyAction(t)
	challenge, options, err := f.svc.BeginPasskeyStepUp(f.ctx, session, intent, webOrigin)
	check(t, err, nil)
	if !slices.Equal(options.CredentialIDs, []string{device.ID()}) || options.Challenge == creation.Challenge {
		t.Fatal("assertion missing fresh challenge or credential allowlist")
	}
	response := assertion(device.Get(t, webOrigin, options.RPID, options.Challenge, creation.UserHandle, 1))
	_, err = f.svc.VerifyPasskeyStepUp(f.ctx, other, challenge.ID, webOrigin, response)
	check(t, err, errcode.AUTH003)
	_, err = f.svc.Verify(f.ctx, session, challenge.ID, f.code(t))
	check(t, err, errcode.AUTH003)
	proof := f.concurrentPasskeyProof(t, session, challenge, response)
	use := func(session ports.HumanSession, intent ports.ActionIntent) error {
		return f.store.commit(func(rows *rows) error {
			_, err := f.svc.ConsumeInTx(f.ctx, tenant{scope: scope, rows: rows}, session, intent, proof)
			return err
		})
	}
	changed := intent
	changed.Digest[0]++
	check(t, use(session, changed), errcode.AUTH003)
	changed = intent
	changed.Resource.Resource.ID[0]++
	check(t, use(session, changed), errcode.AUTH003)
	changed = intent
	changed.Action = "approveApproval"
	check(t, use(session, changed), errcode.AUTH003)
	check(t, use(other, intent), errcode.AUTH003)
	check(t, use(session, intent), nil)
	check(t, use(session, intent), errcode.AUTH003)
	if keys := must(f.svc.ListPasskeys(f.ctx, session, webOrigin))(t); keys[0].LastUsedAt.IsZero() {
		t.Fatal("verified assertion did not advance last use")
	}
}

func (f *fixture) concurrentPasskeyProof(t *testing.T, session ports.HumanSession, challenge ports.StepUpChallenge, input identity.PasskeyAssertion) ports.StepUpToken {
	t.Helper()
	type result struct {
		proof ports.StepUpToken
		err   error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			proof, err := f.svc.VerifyPasskeyStepUp(f.ctx, session, challenge.ID, webOrigin, input)
			results <- result{proof, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	check(t, first.err, nil)
	check(t, second.err, errcode.AUTH003)
	t.Cleanup(first.proof.Destroy)
	return first.proof
}

func TestPasskeyRegistrationRequiresFreshTOTPAndUserVerification(t *testing.T) {
	f := newPasskeyFixture(t)
	session := f.webLogin(t).Session
	for _, bad := range []string{"", "http://manage.example.test", "https://127.0.0.1", "https://[::1]", "https://admin@test", webOrigin + "/app", webOrigin + "?query"} {
		f.store.rows.passkeyOrigin = bad
		_, err := f.svc.ListPasskeys(f.ctx, session, bad)
		check(t, err, errcode.AUTH002)
	}
	f.store.rows.passkeyOrigin = webOrigin
	_, err := f.svc.BeginPasskeyRegistration(f.ctx, session, movedWebOrigin)
	check(t, err, errcode.AUTH002)
	device := passkey.New(t)
	for _, flags := range [][2]bool{{false, true}, {true, false}} {
		device.Present, device.Verified = flags[0], flags[1]
		body, _ := f.registration(t, session, device, "Key")
		proof := f.proof(t, session, f.passkeyIntent(t, "finishPasskeyRegistration", body.RegistrationID, body))
		check(t, f.svc.FinishPasskeyRegistration(f.ctx, session, webOrigin, body, proof), errcode.AUTH003)
	}
	device.Present, device.Verified = true, true
	body, _ := f.registration(t, session, device, "Key")
	check(t, f.svc.FinishPasskeyRegistration(f.ctx, session, webOrigin, body, ports.StepUpToken{}), errcode.AUTH003)
	f.clock.Advance(2 * time.Minute)
	proof := f.proof(t, session, f.passkeyIntent(t, "finishPasskeyRegistration", body.RegistrationID, body))
	check(t, f.svc.FinishPasskeyRegistration(f.ctx, session, webOrigin, body, proof), errcode.AUTH003)
	if len(f.store.rows.passkeys) != 0 {
		t.Fatal("failed registration changed the key set")
	}
}

func TestPasskeyChangesRecheckTheAccountAndDeviceName(t *testing.T) {
	f := newPasskeyFixture(t)
	session := f.webLogin(t).Session
	_, intent := f.passkeyAction(t)
	_, _, err := f.svc.BeginPasskeyStepUp(f.ctx, session, intent, webOrigin)
	check(t, err, errcode.AUTH003)
	f.register(t, session, passkey.New(t), "Phone")
	session = f.webLogin(t).Session
	body, _ := f.registration(t, session, passkey.New(t), "phone")
	finish := func(proof ports.StepUpToken) error {
		return f.svc.FinishPasskeyRegistration(f.ctx, session, webOrigin, body, proof)
	}
	proof := f.proof(t, session, f.passkeyIntent(t, "finishPasskeyRegistration", body.RegistrationID, body))
	check(t, finish(proof), errcode.REQ006)
	for _, label := range []string{"", "  Phone", "Device\nname", "\u202eDevice", string(bytes.Repeat([]byte{'x'}, 65))} {
		body.Label = label
		check(t, finish(ports.StepUpToken{}), errcode.REQ006)
	}
	body.Label = "Laptop"
	proof = f.proof(t, session, f.passkeyIntent(t, "finishPasskeyRegistration", body.RegistrationID, body))
	f.store.rows.passkeyOrigin = ""
	check(t, finish(proof), errcode.AUTH002)
	f.store.rows.passkeyOrigin = webOrigin
	if keys := must(f.svc.ListPasskeys(f.ctx, session, webOrigin))(t); len(keys) != 1 || keys[0].Label != "Phone" {
		t.Fatal("failed registration changed the active keys or invalidated the current session")
	}
}

func TestPasskeyAssertionChecksCeremonyAndAuthenticator(t *testing.T) {
	f := newPasskeyFixture(t)
	device := passkey.New(t)
	options := f.register(t, f.webLogin(t).Session, device, "Phone")
	session := f.webLogin(t).Session
	_, intent := f.passkeyAction(t)
	for _, name := range []string{"presence", "verification", "framed", "origin", "rp", "challenge", "handle", "signature", "counter", "expired"} {
		f.clock.Advance(time.Minute)
		step, request, err := f.svc.BeginPasskeyStepUp(f.ctx, session, intent, webOrigin)
		check(t, err, nil)
		origin, rp, challenge, handle := webOrigin, request.RPID, request.Challenge, options.UserHandle
		switch name {
		case "presence":
			device.Present = false
		case "verification":
			device.Verified = false
		case "framed":
			device.CrossOrigin = true
		case "origin":
			origin = movedWebOrigin
		case "rp":
			rp = "example.test"
		case "challenge":
			challenge = options.Challenge
		case "handle":
			handle = options.Challenge
		case "expired":
			f.clock.Advance(2 * time.Minute)
		case "counter":
			valid := assertion(device.Get(t, origin, rp, challenge, handle, 3))
			proof := must(f.svc.VerifyPasskeyStepUp(f.ctx, session, step.ID, webOrigin, valid))(t)
			proof.Destroy()
			step, request, err = f.svc.BeginPasskeyStepUp(f.ctx, session, intent, webOrigin)
			check(t, err, nil)
			challenge = request.Challenge
		}
		input := assertion(device.Get(t, origin, rp, challenge, handle, 1))
		if name == "signature" {
			input.Signature = passkey.New(t).Get(t, origin, rp, challenge, handle, 1).Signature
		}
		device.Present, device.Verified, device.CrossOrigin = true, true, false
		if _, err := f.svc.VerifyPasskeyStepUp(f.ctx, session, step.ID, webOrigin, input); err == nil {
			t.Fatalf("accepted invalid %s", name)
		} else {
			check(t, err, errcode.AUTH003)
		}
	}
}
