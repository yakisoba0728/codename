//go:build integration

package postgres_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestProjectReaderMembership(t *testing.T) {
	ctx, admin, dsns := migratedFixture(t)
	root, err := filepath.Abs("../../..")
	require(t, err)
	testAPIProcessWith(t, ctx, admin, root, dsns, false, func(f *apiFixture, installation, other work.ID, key []byte) {
		h := newHierarchyFixture(t, f, admin, installation, other, dsns["api"], key)
		a := h.unprivilegedAccount(t, installation, key)
		var initial server.OrganizationPage
		h.call(t, false, "GET", "/api/v1/access", a.token, nil, 200, nil)
		h.call(t, false, "GET", "/api/v1/organizations", a.token, nil, 200, &initial)
		if len(initial.Items) != 0 {
			t.Fatal("account without a membership can see an organization")
		}
		project, env, app := h.seedScopedApplication(t, h.orgID())
		second := newFixtureID(t)
		_, err := admin.Exec(ctx, "INSERT INTO codename.projects(org_id,id,name) VALUES ($1,$2,'second')", h.orgID(), second)
		require(t, err)
		h.call(t, false, "GET", h.org+"/members", h.readOnly, nil, 404, nil)
		h.call(t, false, "GET", h.org+"/projects", a.token, nil, 404, nil)
		input := server.MemberInvitationInput{Access: "read", Role: "member", BaseGeneration: 1, ProjectRef: server.UID(project), UserRef: server.UID(a.id)}
		path := h.org + "/member-invitations"
		headers := h.membershipProof(t, "createMemberInvitation", a.id, input)
		h.callHeaders(t, false, "POST", path, h.token, input, headers, 404, nil) // signer still holds issuance
		execute(t, ctx, admin, "UPDATE codename.installations SET issuance_locked=false")
		stale := input
		stale.BaseGeneration++
		h.callHeaders(t, false, "POST", path, h.token, stale, h.membershipProof(t, "createMemberInvitation", a.id, stale), 409, nil)
		elevated := input
		elevated.Role = "admin"
		bad := h.send(ctx, false, "POST", path, h.token, elevated, headers)
		require(t, bad.err)
		if bad.status < 400 || bad.status >= 500 {
			t.Fatal("elevated membership was not rejected as a client error")
		}
		var issued server.IssuedMemberInvitation
		h.callHeaders(t, false, "POST", path, h.token, input, headers, 200, &issued)
		h.callHeaders(t, false, "POST", path, h.token, input, headers, 409, nil)
		if issued.Invitation.Generation != 1 || issued.Invitation.Phase != "Pending" || issued.Invitation.UserRef != input.UserRef || !strings.HasPrefix(issued.Token, "cdn_invite_") {
			t.Fatal("bad invitation metadata or code")
		}
		listed := h.send(ctx, false, "GET", path, h.token, nil, nil)
		require(t, listed.err)
		if listed.status != 200 || bytes.Contains(listed.body, []byte(issued.Token)) || bytes.Contains(listed.body, []byte("token")) {
			t.Fatal("invitation list returned a secret or failed")
		}
		h.call(t, false, "GET", path, a.token, nil, 404, nil)
		base := server.BaseGeneration{BaseGeneration: 1}
		cancel := h.membershipProof(t, "revokeMemberInvitation", work.ID(issued.Invitation.Id), base)
		h.memberCLI(t, h.token, cancel, nil, "cancel", "--invitation-id", issued.Invitation.Id.String())
		h.callHeaders(t, false, "POST", path+"/"+issued.Invitation.Id.String()+"/revoke", h.token, base, cancel, 200, nil)
		h.callHeaders(t, false, "POST", path+"/"+issued.Invitation.Id.String()+"/accept", a.token,
			server.MemberInvitationAcceptance{BaseGeneration: 1, ProjectRef: input.ProjectRef, Token: &issued.Token}, cancel, 404, nil)
		h.checkExpiredInvitation(t, a, input)
		headers = h.membershipProof(t, "createMemberInvitation", a.id, input)
		file := filepath.Join(t.TempDir(), "invite.code")
		h.memberCLI(t, h.token, headers, &issued.Invitation, "invite", "--user-id", a.id.String(), "--project-id", project.String(),
			"--base-generation", "1", "--invite-file", file)
		data, err := os.ReadFile(file)
		require(t, err)
		issued.Token = strings.TrimSpace(string(data))
		clear(data)
		h.acceptReadInvitation(t, a, issued, file)
		h.checkReaderGrant(t, a, project, env, app, second)
		h.checkOrganizationRoleViews(t, a.token, project)
		h.revokeReader(t, a, input)
		h.checkLocalAccount(t)
		h.checkRegistrationDenial(t, a)
	})
}

func (h *hierarchyFixture) unprivilegedAccount(t *testing.T, installation work.ID, key []byte) *planApprover {
	t.Helper()
	a := &planApprover{id: newFixtureID(t), totpKey: make([]byte, 20)}
	rand.Read(a.totpKey)
	t.Cleanup(func() { clear(a.totpKey) })
	_, err := h.admin.Exec(h.ctx, `INSERT INTO codename.users(id,installation_id,account_name,password_phc,mfa_ciphertext)
    SELECT $1,installation_id,$2,password_phc,$3 FROM codename.users WHERE installation_id=$4 AND account_name=$5`,
		a.id, approverAccount, sealTOTP(t, key, installation, a.id, a.totpKey), installation, apiAccount)
	require(t, err)
	a.login(t, h.apiFixture, time.Now().Unix()/30-1)
	return a
}

func (h *hierarchyFixture) membershipProof(t *testing.T, action model.Action, target work.ID, input any) map[string]string {
	t.Helper()
	data, err := json.Marshal(input)
	require(t, err)
	proof := h.prove(t, ports.ActionIntent{Action: action, Digest: sha256.Sum256(data),
		Resource: ports.ScopedResource{Scope: h.refAtOrg(), Resource: work.ResourceRef{ID: target}}})
	return map[string]string{"Idempotency-Key": rand.Text(), "Codename-Step-Up": proof}
}

func (h *hierarchyFixture) acceptReadInvitation(t *testing.T, a *planApprover, issued server.IssuedMemberInvitation, file string) {
	t.Helper()
	input := server.MemberInvitationAcceptance{ProjectRef: issued.Invitation.ProjectRef, BaseGeneration: 1, Token: &issued.Token}
	payload, err := json.Marshal(input)
	require(t, err)
	digest := work.Digest(sha256.Sum256(payload))
	challenge := server.StepUpIntent{Operation: "acceptMemberInvitation", OrgRef: new(server.UID(h.orgID())), TargetRef: &issued.Invitation.Id, RequestDigest: new("sha256:" + digest.String())}
	const start = "/api/v1/auth/step-up/challenge"
	h.call(t, false, "POST", start, h.token, challenge, 404, nil)
	wrong := challenge
	wrong.TargetRef = new(server.UID(newFixtureID(t)))
	h.call(t, false, "POST", start, a.token, wrong, 404, nil)
	var code server.StepUpChallenge
	h.call(t, false, "POST", start, a.token, challenge, 200, &code)
	var proof server.StepUpProofIssued
	h.call(t, false, "POST", "/api/v1/auth/step-up/verify", a.token, server.StepUpProofInput{
		ChallengeId: code.ChallengeId, Totp: new(totpCode(a.totpKey, time.Now().Unix()/30)),
	}, 200, &proof)
	headers := map[string]string{"Idempotency-Key": rand.Text(), "Codename-Step-Up": strings.TrimPrefix(proof.Proof, "cdn_step_")}
	path := h.org + "/member-invitations/" + issued.Invitation.Id.String() + "/accept"
	wrongProject := input
	wrongProject.ProjectRef = server.UID(newFixtureID(t))
	h.callHeaders(t, false, "POST", path, a.token, wrongProject, headers, 403, nil)
	// A failed audit must roll back the proof, grant and session revocation.
	execute(t, h.ctx, h.admin, "ALTER TABLE codename.audit_events ADD CONSTRAINT test_invite_audit CHECK (action <> 'acceptMemberInvitation') NOT VALID")
	h.callHeaders(t, false, "POST", path, a.token, input, headers, 500, nil)
	execute(t, h.ctx, h.admin, "ALTER TABLE codename.audit_events DROP CONSTRAINT test_invite_audit")
	var member server.Membership
	h.memberCLI(t, a.token, headers, &member, "accept", "--invitation-id", issued.Invitation.Id.String(),
		"--project-id", input.ProjectRef.String(), "--invite-file", file)
	if member.Role != "member" || member.ProjectRef == nil || *member.ProjectRef != input.ProjectRef || member.Access == nil || *member.Access != "read" {
		t.Fatal("acceptance did not return the requested fixed read grant")
	}
	h.call(t, false, "GET", "/api/v1/auth/session", a.token, nil, 401, nil)
	a.login(t, h.apiFixture, time.Now().Unix()/30+1)
	h.callHeaders(t, false, "POST", path, a.token, input, headers, 404, nil)
}

func (h *hierarchyFixture) checkReaderGrant(t *testing.T, a *planApprover, project, env, app, other work.ID) {
	t.Helper()
	var visible server.OrganizationPage
	h.call(t, false, "GET", "/api/v1/organizations", a.token, nil, 200, &visible)
	if len(visible.Items) != 1 || visible.Items[0].Metadata.Uid != server.UID(h.orgID()) {
		t.Fatal("reader organization was not isolated")
	}
	status := visible.Items[0].Status
	if status.MembershipRole == nil || *status.MembershipRole != "member" || status.ReadProjectRef == nil || work.ID(*status.ReadProjectRef) != project {
		t.Fatal("organization list did not identify the project-only session")
	}
	var projects server.ProjectPage
	h.call(t, false, "GET", h.org+"/projects", a.token, nil, 200, &projects)
	if len(projects.Items) != 1 || projects.Items[0].Metadata.Uid != server.UID(project) {
		t.Fatal("project list escaped the read grant")
	}
	projectPath := h.org + "/projects/" + project.String()
	environment := projectPath + "/environments/" + env.String()
	for _, path := range []string{"/api/v1/access", h.org, projectPath, projectPath + "/environments", environment, environment + "/applications", environment + "/applications/" + app.String()} {
		h.call(t, false, "GET", path, a.token, nil, 200, nil)
	}
	for _, path := range []string{h.org + "/projects/" + other.String(), h.org + "/projects/" + other.String() + "/environments",
		"/api/v1/organizations/" + h.other.String(), h.org + "/members", h.org + "/tokens", h.org + "/servers", h.org + "/member-invitations"} {
		h.call(t, false, "GET", path, a.token, nil, 404, nil)
	}
	h.plan(t, h.org+"/projects/plan", a.token, server.NamedPlan{Name: "no-write"}, 404)
}

func (h *hierarchyFixture) checkOrganizationRoleViews(t *testing.T, reader string, project work.ID) {
	t.Helper()
	var adminOrg, readerOrg, tokenOrg server.Organization
	h.call(t, false, "GET", h.org, h.token, nil, 200, &adminOrg)
	h.call(t, false, "GET", h.org, reader, nil, 200, &readerOrg)
	h.call(t, false, "GET", h.org, h.readOnly, nil, 200, &tokenOrg)
	a, r, pat := adminOrg.Status, readerOrg.Status, tokenOrg.Status
	if a == nil || a.MembershipRole == nil || *a.MembershipRole != "admin" || a.ReadProjectRef != nil {
		t.Fatal("organization detail does not identify an administrator")
	}
	if r == nil || r.MembershipRole == nil || *r.MembershipRole != "member" || r.ReadProjectRef == nil || work.ID(*r.ReadProjectRef) != project {
		t.Fatal("organization detail does not identify the current reader grant")
	}
	if pat == nil || pat.MembershipRole != nil || pat.ReadProjectRef != nil {
		t.Fatal("organization detail assigned a human role to an automation credential")
	}
	av, rv, tv := adminOrg.Metadata.ResourceVersion, readerOrg.Metadata.ResourceVersion, tokenOrg.Metadata.ResourceVersion
	if av == rv || rv == tv || av == tv {
		t.Fatal("distinct organization role representations share a cache version")
	}
	var visible server.OrganizationPage
	h.call(t, false, "GET", "/api/v1/organizations", h.readOnly, nil, 200, &visible)
	if len(visible.Items) != 1 || visible.Items[0].Status == nil ||
		visible.Items[0].Status.MembershipRole != nil || visible.Items[0].Status.ReadProjectRef != nil {
		t.Fatal("organization list exposed the issuer's role to automation")
	}
}

func (h *hierarchyFixture) revokeReader(t *testing.T, a *planApprover, input server.MemberInvitationInput) {
	t.Helper()
	base := server.BaseGeneration{BaseGeneration: 1}
	admin := work.ID(h.session.Subject)
	headers := h.membershipProof(t, "revokeMember", admin, base)
	h.callHeaders(t, false, "POST", h.org+"/members/"+admin.String()+"/revoke", h.token, base, headers, 404, nil)
	headers = h.membershipProof(t, "revokeMember", a.id, base)
	h.memberCLI(t, h.token, headers, nil, "revoke", "--user-id", a.id.String())
	h.callHeaders(t, false, "POST", h.org+"/members/"+a.id.String()+"/revoke", h.token, base, headers, 200, nil)
	h.call(t, false, "GET", "/api/v1/auth/session", a.token, nil, 401, nil)
	var roles, sessions int
	require(t, h.admin.QueryRow(h.ctx, `SELECT count(*) FILTER (WHERE event_kind='role-removed'),
        count(*) FILTER (WHERE event_kind='session-revoked')
        FROM codename.checkpoint_revocation_sources WHERE subject_ref LIKE '%' || $1::text || '%'`,
		a.id.String()).Scan(&roles, &sessions))
	if roles != 2 || sessions != 2 {
		t.Fatalf("checkpoint evidence: %d roles, %d sessions", roles, sessions)
	}
	var members server.MembershipPage
	h.call(t, false, "GET", h.org+"/members", h.token, nil, 200, &members)
	if len(members.Items) != 2 {
		t.Fatal("membership evidence disappeared")
	}
	for _, m := range members.Items {
		if m.Role == "admin" && m.RevokedAt != nil || m.Role == "member" && (m.RevokedAt == nil || m.Generation != 2) {
			t.Fatal("wrong member revoked")
		}
	}
	headers = h.membershipProof(t, "createMemberInvitation", a.id, input)
	h.callHeaders(t, false, "POST", h.org+"/member-invitations", h.token, input, headers, 404, nil)
}

func (h *hierarchyFixture) memberCLI(t *testing.T, bearer string, headers map[string]string, out any, action string, args ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	proof := headers["Codename-Step-Up"]
	opts := h.cliOptions(bearer, strings.NewReader(proof), &stdout, &stderr)
	command := []string{"member", action, "--org-id", h.orgID().String(), "--step-up-stdin", "--idempotency-key", headers["Idempotency-Key"], "-o", "json"}
	code := cli.Run(h.ctx, append(command, args...), opts)
	for _, data := range []string{stdout.String(), stderr.String()} {
		if strings.Contains(data, "cdn_invite_") || strings.Contains(data, bearer) || strings.Contains(data, proof) {
			t.Fatal("credential escaped the CLI")
		}
	}
	if code != 0 {
		t.Fatalf("member %s exited %d: %s", action, code, stderr.String())
	}
	if out != nil {
		require(t, json.Unmarshal(stdout.Bytes(), out))
	}
}

func (h *hierarchyFixture) checkLocalAccount(t *testing.T) {
	t.Helper()
	const account = "local-reader@example.test"
	h.clock.now = time.Unix(h.nextStep*30, 0)
	ctx := ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t)))
	adminPassword := secretvalue.New([]byte(h.password))
	defer adminPassword.Destroy()
	challenge, err := h.auth.BeginLogin(ctx, apiAccount, adminPassword)
	require(t, err)
	defer challenge.Token.Destroy()
	password := secretvalue.New([]byte(rand.Text()))
	defer password.Destroy()
	var key []byte
	defer func() { clear(key) }()
	confirm := func(uri secretvalue.Value) (identity.LocalAccountProof, error) {
		err := uri.Reveal(func(data []byte) error {
			parsed, err := url.Parse(string(data))
			if err != nil {
				return err
			}
			key, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(parsed.Query().Get("secret"))
			return err
		})
		if err != nil {
			return identity.LocalAccountProof{}, err
		}
		return identity.LocalAccountProof{Administrator: secretvalue.New([]byte(h.code(h.nextStep))),
			NewAccount: secretvalue.New([]byte(totpCode(key, h.nextStep)))}, nil
	}
	ctx = ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t)))
	created, err := h.auth.RegisterLocalAccount(ctx, challenge.Token, account, password, confirm)
	require(t, err)
	for _, code := range created.RecoveryCodes {
		code.Destroy()
	}
	if len(created.RecoveryCodes) != 10 || created.Subject == h.session.Subject {
		t.Fatal("bad local account result")
	}
	var count int
	require(t, h.admin.QueryRow(h.ctx, "SELECT count(*) FROM codename.memberships WHERE user_id=$1", work.ID(created.Subject)).Scan(&count))
	if count != 0 {
		t.Fatal("local account was granted privileges")
	}
	require(t, h.admin.QueryRow(h.ctx, "SELECT count(*) FROM codename.human_sessions WHERE user_id=$1", work.ID(created.Subject)).Scan(&count))
	if count != 0 {
		t.Fatal("local enrollment issued a session")
	}
	h.nextStep++
	h.clock.now = time.Unix(h.nextStep*30, 0)
	login, err := h.auth.BeginLogin(ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t))), account, password)
	require(t, err)
	defer login.Token.Destroy()
	code := secretvalue.New([]byte(totpCode(key, h.nextStep)))
	defer code.Destroy()
	session, err := h.auth.FinishLogin(ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t))), login.Token, identity.TOTP, code)
	require(t, err)
	defer session.Token.Destroy()
	if session.Session.Subject != created.Subject {
		t.Fatal("wrong new account")
	}
}

func (h *hierarchyFixture) checkExpiredInvitation(t *testing.T, a *planApprover, input server.MemberInvitationInput) {
	t.Helper()
	var issued server.IssuedMemberInvitation
	headers := h.membershipProof(t, "createMemberInvitation", a.id, input)
	h.callHeaders(t, false, "POST", h.org+"/member-invitations", h.token, input, headers, 200, &issued)
	_, err := h.admin.Exec(h.ctx, `UPDATE codename.member_invitations SET created_at=created_at-interval '11 minutes',
        expires_at=expires_at-interval '11 minutes' WHERE id=$1`, issued.Invitation.Id.String())
	require(t, err)
	challenge := server.StepUpIntent{Operation: "acceptMemberInvitation", OrgRef: new(server.UID(h.orgID())),
		TargetRef: &issued.Invitation.Id, RequestDigest: new("sha256:" + strings.Repeat("a", 64))}
	h.call(t, false, "POST", "/api/v1/auth/step-up/challenge", a.token, challenge, 404, nil)
	var page server.MemberInvitationPage
	h.call(t, false, "GET", h.org+"/member-invitations", h.token, nil, 200, &page)
	for _, row := range page.Items {
		if row.Id == issued.Invitation.Id && row.Phase == "Expired" && row.Generation == 2 {
			return
		}
	}
	t.Fatal("expired invitation still usable")
}

// Even a valid password and a fresh TOTP do not authorize a non-admin to
// inject another login through the local installation path.
func (h *hierarchyFixture) checkRegistrationDenial(t *testing.T, a *planApprover) {
	t.Helper()
	const forbidden = "not-registered@example.test"
	h.nextStep++
	h.clock.now = time.Unix(h.nextStep*30, 0)
	password := secretvalue.New([]byte(h.password))
	defer password.Destroy()
	challenge, err := h.auth.BeginLogin(ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t))), approverAccount, password)
	require(t, err)
	defer challenge.Token.Destroy()
	confirm := func(uri secretvalue.Value) (identity.LocalAccountProof, error) {
		var key []byte
		err := uri.Reveal(func(raw []byte) error {
			parsed, err := url.Parse(string(raw))
			if err != nil {
				return err
			}
			key, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(parsed.Query().Get("secret"))
			return err
		})
		defer clear(key)
		if err != nil {
			return identity.LocalAccountProof{}, err
		}
		return identity.LocalAccountProof{Administrator: secretvalue.New([]byte(totpCode(a.totpKey, h.nextStep))),
			NewAccount: secretvalue.New([]byte(totpCode(key, h.nextStep)))}, nil
	}
	created, err := h.auth.RegisterLocalAccount(ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t))), challenge.Token, forbidden, password, confirm)
	if err == nil || len(created.RecoveryCodes) != 0 {
		t.Fatal("non-admin granted a login")
	}
	var anyAccount bool
	require(t, h.admin.QueryRow(h.ctx, "SELECT EXISTS(SELECT FROM codename.users WHERE account_name=$1)", forbidden).Scan(&anyAccount))
	if anyAccount {
		t.Fatal("failed registration committed")
	}
}
