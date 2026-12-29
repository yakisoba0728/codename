//go:build integration

package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/requestproof"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit/passkey"
	"github.com/jackc/pgx/v5"
)

const passkeyOrigin = "https://manage.example.test:7400"

type passkeyLab struct {
	admin        *pgx.Conn
	ctx          context.Context
	store        *postgres.IdentityStore
	service      *identity.Service
	clock        *testClock
	installation work.ID
	password     secretvalue.Value
	totp         []byte
}

func newPasskeyLab(t *testing.T) *passkeyLab {
	t.Helper()
	ctx, admin, roles := migratedFixture(t)
	checkRegistry(t, ctx, admin)
	installation := newFixtureID(t)
	_, err := admin.Exec(ctx, `INSERT INTO codename.installations(id,access_profile,isolation_profile,management_origin)
VALUES ($1,'local','standard',$2)`, installation.String(), passkeyOrigin)
	require(t, err)
	material := make([]byte, 32)
	rand.Read(material)
	defer clear(material)
	setup := secretvalue.New([]byte(provisionSetup(t, ctx, roles["recovery"], installation, material)))
	defer setup.Destroy()
	db, err := postgres.Open(ctx, roles["api"], postgres.API, 4)
	require(t, err)
	t.Cleanup(db.Close)
	key := secretvalue.New(material)
	defer key.Destroy()
	store, err := postgres.NewIdentityStore(db, installation, key)
	require(t, err)
	clock := &testClock{now: time.Now().UTC().Truncate(time.Second)}
	service, err := identity.New(store, clock, id.Random{}, installation, key)
	require(t, err)
	subject, err := model.NewSubject(model.SubjectID(installation), model.SubjectHuman)
	require(t, err)
	operator, err := model.NewInstallAction(installation, subject, model.InstallBootstrap)
	require(t, err)
	lab := &passkeyLab{admin: admin, ctx: ctx, store: store, service: service, clock: clock,
		installation: installation, password: secretvalue.New([]byte(rand.Text()))}
	t.Cleanup(lab.password.Destroy)
	start, err := service.BeginBootstrap(lab.request(t), operator, setup, lab.password, apiAccount)
	require(t, err)
	defer start.TOTPURI.Destroy()
	require(t, start.TOTPURI.Reveal(func(raw []byte) error {
		uri, parseErr := url.Parse(string(raw))
		if parseErr != nil {
			return parseErr
		}
		var decodeErr error
		lab.totp, decodeErr = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(uri.Query().Get("secret"))
		return decodeErr
	}))
	t.Cleanup(func() { clear(lab.totp) })
	owner, err := service.CompleteBootstrap(lab.request(t), operator, setup, start.ID, lab.code(t))
	require(t, err)
	for _, code := range owner.RecoveryCodes {
		code.Destroy()
	}
	return lab
}

func (l *passkeyLab) request(t *testing.T) context.Context {
	return ports.WithRequestID(l.ctx, model.RequestID(newFixtureID(t)))
}

func (l *passkeyLab) code(t *testing.T) secretvalue.Value {
	l.clock.now = l.clock.now.Add(31 * time.Second)
	code := secretvalue.New([]byte(totpCode(l.totp, l.clock.now.Unix()/30)))
	t.Cleanup(code.Destroy)
	return code
}

func (l *passkeyLab) login(t *testing.T, web bool) identity.IssuedSession {
	t.Helper()
	login, err := l.service.BeginLogin(l.request(t), apiAccount, l.password)
	require(t, err)
	defer login.Token.Destroy()
	var issued identity.IssuedSession
	if web {
		issued, err = l.service.FinishWebLogin(l.request(t), login.Token, identity.TOTP, l.code(t), passkeyOrigin)
	} else {
		issued, err = l.service.FinishLogin(l.request(t), login.Token, identity.TOTP, l.code(t))
	}
	require(t, err)
	t.Cleanup(issued.Token.Destroy)
	return issued
}

func (l *passkeyLab) proof(t *testing.T, session ports.HumanSession, action model.Action, target work.ID, body any) ports.StepUpToken {
	t.Helper()
	raw, err := json.Marshal(body)
	require(t, err)
	digest, err := requestproof.Digest(raw)
	require(t, err)
	intent := ports.ActionIntent{Action: action, Digest: digest, Resource: ports.ScopedResource{
		Scope: model.ScopeRef{InstallationID: l.installation}, Resource: work.ResourceRef{ID: target}}}
	step, err := l.service.Begin(l.store.WithSession(l.request(t), session), session, intent, nil)
	require(t, err)
	proof, err := l.service.Verify(l.store.WithSession(l.request(t), session), session, step.ID, l.code(t))
	require(t, err)
	t.Cleanup(proof.Destroy)
	return proof
}

func (l *passkeyLab) register(t *testing.T, device *passkey.Device, label string) identity.RegistrationOptions {
	t.Helper()
	issued := l.login(t, true)
	ctx := l.store.WithSession(l.request(t), issued.Session)
	options, err := l.service.BeginPasskeyRegistration(ctx, issued.Session, passkeyOrigin)
	require(t, err)
	response := device.Create(t, passkeyOrigin, options.RPID, options.Challenge)
	input := identity.PasskeyRegistration{RegistrationID: options.RegistrationID, Label: label,
		CredentialID: response.CredentialID, ClientDataJSON: response.ClientDataJSON, AttestationObject: response.AttestationObject}
	proof := l.proof(t, issued.Session, "finishPasskeyRegistration", input.RegistrationID, input)
	ctx = l.store.WithSession(l.request(t), issued.Session)
	require(t, l.service.FinishPasskeyRegistration(ctx, issued.Session, passkeyOrigin, input, proof))
	_, err = l.service.AuthenticateWebSession(l.ctx, issued.Token, passkeyOrigin)
	expectCode(t, err, errcode.AUTH001)
	return options
}

func (l *passkeyLab) use(t *testing.T, session ports.HumanSession, device *passkey.Device, handle string) {
	t.Helper()
	ctx := l.store.WithSession(l.request(t), session)
	org, err := l.store.OwnerOrganization(ctx)
	require(t, err)
	user, err := model.NewSubject(session.Subject, model.SubjectHuman)
	require(t, err)
	scope, err := model.NewTenantScope(user, work.ScopeOrganization, model.ScopeRef{InstallationID: l.installation, OrganizationID: org})
	require(t, err)
	intent := ports.ActionIntent{Action: "approveApproval", Digest: work.Digest{9},
		Resource: ports.ScopedResource{Scope: scope.Ref(), Resource: work.ResourceRef{ID: newFixtureID(t)}}}
	step, options, err := l.service.BeginPasskeyStepUp(ctx, session, intent, passkeyOrigin)
	require(t, err)
	result := device.Get(t, passkeyOrigin, options.RPID, options.Challenge, handle, 1)
	response := identity.PasskeyAssertion{CredentialID: result.CredentialID, ClientDataJSON: result.ClientDataJSON,
		AuthenticatorData: result.AuthenticatorData, Signature: result.Signature, UserHandle: result.UserHandle}
	verify := func() (ports.StepUpToken, error) {
		return l.service.VerifyPasskeyStepUp(l.store.WithSession(l.request(t), session), session, step.ID, passkeyOrigin, response)
	}
	proof, err := verify()
	require(t, err)
	defer proof.Destroy()
	_, err = verify()
	expectCode(t, err, errcode.AUTH003)
	consume := func(forAction ports.ActionIntent) error {
		return l.store.InTenantTx(l.store.WithSession(l.request(t), session), scope, ports.ReadWrite,
			func(ctx context.Context, tx ports.TenantTx) error {
				_, err := l.service.ConsumeInTx(ctx, tx, session, forAction, proof)
				return err
			})
	}
	changed := intent
	changed.Digest[0]++
	expectCode(t, consume(changed), errcode.AUTH003)
	require(t, consume(intent))
	expectCode(t, consume(intent), errcode.AUTH003)
}

func TestAdministratorPasskeys(t *testing.T) {
	l := newPasskeyLab(t)
	device := passkey.New(t)
	creation := l.register(t, device, "First")
	l.register(t, passkey.New(t), "Second")
	issued := l.login(t, true)
	session := issued.Session
	l.use(t, session, device, creation.UserHandle)
	keys, err := l.service.ListPasskeys(l.store.WithSession(l.request(t), session), session, passkeyOrigin)
	require(t, err)
	if len(keys) != 2 || keys[0].Label != "First" || keys[0].LastUsedAt.IsZero() || !keys[1].LastUsedAt.IsZero() {
		t.Fatal("expected two passkeys and only one last-use update")
	}
	l.checkPasskeyVisibility(t, session.Subject)
	remove := keys[0].ID
	proof := l.proof(t, session, "revokePasskey", remove, map[string]work.ID{"passkeyId": remove})
	ctx := l.store.WithSession(l.request(t), session)
	require(t, l.service.RevokePasskey(ctx, session, passkeyOrigin, remove, proof))
	_, err = l.service.AuthenticateWebSession(l.ctx, issued.Token, passkeyOrigin)
	expectCode(t, err, errcode.AUTH001)
	current := l.login(t, true)
	keys, err = l.service.ListPasskeys(l.store.WithSession(l.request(t), current.Session), current.Session, passkeyOrigin)
	require(t, err)
	if len(keys) != 1 || keys[0].Label != "Second" {
		t.Fatal("revoke did not preserve the other key")
	}
	var changes, verifiedUses int
	require(t, l.admin.QueryRow(l.ctx, `SELECT count(*) FILTER (WHERE action IN ('finishPasskeyRegistration','revokePasskey')),
	count(*) FILTER (WHERE action='approveApproval') FROM codename.mfa_consumptions`).Scan(&changes, &verifiedUses))
	if changes != 3 || verifiedUses != 1 {
		t.Fatal("proof consumption was not atomic")
	}
	l.checkOriginMove(t, current)
}

func (l *passkeyLab) checkPasskeyVisibility(t *testing.T, subject model.SubjectID) {
	t.Helper()
	tx, err := l.admin.Begin(l.ctx)
	require(t, err)
	defer func() { require(t, tx.Rollback(l.ctx)) }()
	_, err = tx.Exec(l.ctx, "SET LOCAL ROLE codename_api")
	require(t, err)
	visible := func(user work.ID) int {
		t.Helper()
		_, err := tx.Exec(l.ctx, "SELECT set_config('app.subject_id',$1,true)", user.String())
		require(t, err)
		var count int
		require(t, tx.QueryRow(l.ctx, "SELECT count(*) FROM codename.administrator_passkeys").Scan(&count))
		return count
	}
	if visible(work.ID(subject)) != 2 || visible(newFixtureID(t)) != 0 {
		t.Fatal("passkey visibility did not follow the current subject")
	}
	tag, err := tx.Exec(l.ctx, "UPDATE codename.administrator_passkeys SET revoked_at=now()")
	require(t, err)
	if tag.RowsAffected() != 0 {
		t.Fatal("another subject could revoke passkeys")
	}
}

func (l *passkeyLab) checkOriginMove(t *testing.T, current identity.IssuedSession) {
	t.Helper()
	bearer := l.login(t, false)
	pending, err := l.service.BeginLogin(l.request(t), apiAccount, l.password)
	require(t, err)
	defer pending.Token.Destroy()
	for _, origin := range []string{"https://manage.example.test:7443", passkeyOrigin} {
		_, err = l.admin.Exec(l.ctx, `UPDATE codename.installations SET management_origin=$1 WHERE id=$2`, origin, l.installation.String())
		require(t, err)
		_, err = l.service.AuthenticateWebSession(l.ctx, current.Token, passkeyOrigin)
		expectCode(t, err, errcode.AUTH001)
		_, err = l.service.AuthenticateSession(l.ctx, bearer.Token)
		expectCode(t, err, errcode.AUTH001)
	}
	_, err = l.service.FinishLogin(l.request(t), pending.Token, identity.TOTP, l.code(t))
	expectCode(t, err, errcode.AUTH001)
	session := l.login(t, true).Session
	keys, err := l.service.ListPasskeys(l.store.WithSession(l.request(t), session), session, passkeyOrigin)
	require(t, err)
	if len(keys) != 0 {
		t.Fatal("returning to an origin reactivated a previous passkey")
	}
	_, err = l.admin.Exec(l.ctx, "UPDATE codename.memberships SET revoked_at=now() WHERE user_id=$1", work.ID(session.Subject).String())
	require(t, err)
	_, err = l.service.ListPasskeys(l.store.WithSession(l.request(t), session), session, passkeyOrigin)
	expectCode(t, err, errcode.AUTH002)
}
