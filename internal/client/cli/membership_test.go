package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/requestproof"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/testkit/fileaccess"
)

const (
	memberOrg     = "00000000-0000-4000-8000-000000000001"
	memberProject = "00000000-0000-4000-8000-000000000002"
	memberUser    = "00000000-0000-4000-8000-000000000003"
	memberInvite  = "00000000-0000-4000-8000-000000000004"
)

var invitationCode = "cdn_invite_" + strings.Repeat("A", 43)

type membershipServer struct {
	stepUpServer
	requests   int
	withdrawal string
}

func (s *membershipServer) Do(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/auth/step-up/") {
		return s.stepUpServer.Do(r)
	}
	s.requests++
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	defer clear(body)
	if r.Header.Get("Codename-Step-Up") != stepUpProof || r.Header.Get("Idempotency-Key") == "" || len(s.intents) != s.requests {
		s.t.Fatal("missing fresh proof or replay key")
	}
	current := s.intents[len(s.intents)-1]
	digest, err := requestproof.Digest(body)
	if err != nil || current.RequestDigest == nil || *current.RequestDigest != "sha256:"+digest.String() ||
		current.OrgRef == nil || current.OrgRef.String() != memberOrg || current.ProjectRef != nil || current.TargetRef == nil {
		s.t.Fatal("wrong invitation proof scope or digest")
	}
	const base = "/api/v1/organizations/" + memberOrg + "/member-invitations"
	reply := ""
	switch r.URL.Path {
	case base:
		var invite client.MemberInvitationInput
		if json.Unmarshal(body, &invite) != nil || invite.UserRef.String() != memberUser || invite.ProjectRef.String() != memberProject || invite.Access != "read" ||
			invite.Role != "member" || invite.BaseGeneration != 3 || current.Operation != "createMemberInvitation" || current.TargetRef.String() != memberUser {
			s.t.Fatal("bad invite or step-up binding")
		}
		reply = `{"token":"` + invitationCode + `","invitation":{"id":"` + memberInvite + `","userRef":"` + memberUser + `","projectRef":"` + memberProject + `","role":"member","access":"read","phase":"Pending","generation":1,"createdAt":"2026-12-29T09:00:00Z","expiresAt":"2026-12-29T09:10:00Z"}}`
	case base + "/" + memberInvite + "/accept":
		var accept client.MemberInvitationAcceptance
		if json.Unmarshal(body, &accept) != nil || accept.Token == nil || *accept.Token != invitationCode || accept.ProjectRef.String() != memberProject || accept.BaseGeneration != 1 ||
			current.Operation != "acceptMemberInvitation" || current.TargetRef.String() != memberInvite {
			s.t.Fatal("bad acceptance or step-up binding")
		}
		reply = `{"role":"member","access":"read","userRef":"` + memberUser + `","projectRef":"` + memberProject + `","generation":1}`
	case base + "/" + memberInvite + "/revoke":
		if current.Operation != "revokeMemberInvitation" || current.TargetRef.String() != memberInvite || string(body) != `{"baseGeneration":1}` {
			s.t.Fatal("wrong invitation cancellation")
		}
		reply = s.withdrawal
	case "/api/v1/organizations/" + memberOrg + "/members/" + memberUser + "/revoke":
		if current.Operation != "revokeMember" || current.TargetRef.String() != memberUser || string(body) != `{"baseGeneration":1}` {
			s.t.Fatal("wrong membership revocation")
		}
		reply = s.withdrawal
	default:
		s.t.Fatalf("unexpected membership route %s", r.URL.Path)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func (s *membershipServer) run(args []string) (int, string) {
	s.t.Helper()
	var output bytes.Buffer
	status := cli.Run(s.t.Context(), args, cli.Options{Stdout: &output, Stderr: &output, Stdin: strings.NewReader("123456\n"),
		Getenv: func(key string) string {
			return map[string]string{"CODENAME_SERVER": stepUpOrigin, "CODENAME_TOKEN": "test-token"}[key]
		},
		NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
			return client.NewClient(stepUpOrigin, client.WithHTTPClient(s))
		},
	})
	for _, secret := range []string{invitationCode, stepUpProof, "123456"} {
		if strings.Contains(output.String(), secret) {
			s.t.Fatal("invitation, proof or TOTP was printed")
		}
	}
	return status, output.String()
}

func TestMemberCLIProtectsInvitationAndBindsFreshProof(t *testing.T) {
	server := &membershipServer{stepUpServer: stepUpServer{t: t}}
	file := filepath.Join(t.TempDir(), "invitation.code")
	run := func(action string, flags ...string) int {
		t.Helper()
		args := []string{"member", action, "--org-id", memberOrg, "--project-id", memberProject, "--invite-file", file, "--totp-stdin", "-o", "json"}
		status, _ := server.run(append(args, flags...))
		return status
	}
	invite := []string{"--user-id", memberUser, "--base-generation", "3"}
	if run("invite", invite...) != 0 {
		t.Fatal("invitation failed")
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != invitationCode+"\n" {
		t.Fatal("file does not contain exactly one code")
	}
	requirePrivateCLIOutput(t, file)
	if run("invite", invite...) == 0 || len(server.intents) != 1 {
		t.Fatal("occupied destination was not rejected before MFA")
	}
	if run("accept", "--invitation-id", memberInvite) != 0 || server.requests != 2 {
		t.Fatal("acceptance failed")
	}
	if err := fileaccess.Share(t, file, 0o644); err != nil {
		t.Fatal(err)
	}
	if run("accept", "--invitation-id", memberInvite) == 0 || len(server.intents) != 2 {
		t.Fatal("public input was not refused before MFA")
	}
}

func TestMemberDirectoryUsesExplicitColumnsAndPreservesCursor(t *testing.T) {
	const reader = `"userRef":"` + memberUser + `","role":"member","access":"read","projectRef":"` + memberProject + `"`
	const timing = `"createdAt":"2026-12-29T09:00:00Z","expiresAt":"2026-12-29T09:10:00Z"`
	for _, tc := range []struct {
		cmd, json, want string
	}{
		{"list", `{"userRef":"` + memberOrg + `","role":"admin","generation":1},{` + reader + `,"generation":2,"revokedAt":"2026-12-29T09:03:00Z"}`, "2026-12-29T09:03:00Z"},
		{"invites", `{"id":"` + memberInvite + `",` + reader + `,` + timing + `,"phase":"Pending","generation":1}`, memberInvite},
	} {
		api := &formAPI{t: t, readResult: `{"items":[` + tc.json + `],"nextPageToken":"next-page"}`}
		status, display := api.invoke("member", tc.cmd, "--org-id", memberOrg, "--output", "table")
		if status != 0 || strings.Contains(display, "{") {
			t.Fatalf("%s: status %d: %s", tc.cmd, status, display)
		}
		for _, want := range []string{memberUser, memberProject, tc.want, "--page-token", "next-page", "read"} {
			if !strings.Contains(display, want) {
				t.Errorf("missing %s in %s", want, display)
			}
		}
		status, encoded := api.invoke("member", tc.cmd, "--org-id", memberOrg, "--output", "json")
		if status != 0 || !json.Valid([]byte(encoded)) || !strings.Contains(encoded, "nextPageToken") {
			t.Errorf("machine result corrupted: %s", encoded)
		}
	}
}

func TestMemberDirectoryRejectsMalformedOrPrivateResponses(t *testing.T) {
	for _, body := range []string{
		`{"items":null}`,
		`{"items":[{"userRef":"` + memberUser + `","role":"admin","generation":1},{}]}`,
		`{"items":[{"userRef":"` + memberUser + `","role":"member","generation":1}]}`,
		`{"items":[],"nextPageToken":"` + invitationCode + `"}`,
	} {
		api := &formAPI{t: t, readResult: body}
		status, display := api.invoke("member", "list", "--org-id", memberOrg, "--output", "table")
		if status == 0 || strings.Contains(display, memberUser) || strings.Contains(display, invitationCode) {
			t.Fatalf("bad response accepted or partially printed: %d", status)
		}
	}
}

func TestMemberCLIRequiresMatchingRevocationReceipt(t *testing.T) {
	const scope = `"userRef":"` + memberUser + `","role":"member","access":"read","projectRef":"` + memberProject + `","generation":2`
	const member = `{` + scope + `,"revokedAt":"2026-12-29T09:02:00Z"}`
	const invitation = `{"id":"` + memberInvite + `",` + scope + `,"phase":"Revoked","createdAt":"2026-12-29T09:00:00Z","expiresAt":"2026-12-29T09:10:00Z"}`
	for _, tc := range []struct {
		action, receipt string
		ok              bool
	}{
		{"revoke", member, true},
		{"revoke", strings.Replace(member, memberUser, memberInvite, 1), false},
		{"revoke", strings.Replace(member, `"read"`, `"write"`, 1), false},
		{"cancel", invitation, true},
		{"cancel", strings.Replace(invitation, memberInvite, memberOrg, 1), false},
		{"cancel", strings.Replace(invitation, "Revoked", "Accepted", 1), false},
		{"cancel", strings.Replace(invitation, "09:10", "09:11", 1), false},
	} {
		server := &membershipServer{stepUpServer: stepUpServer{t: t}, withdrawal: tc.receipt}
		args := []string{"member", tc.action, "--org-id", memberOrg, "--totp-stdin", "-o", "json"}
		if tc.action == "cancel" {
			args = append(args, "--invitation-id", memberInvite)
		} else {
			args = append(args, "--user-id", memberUser)
		}
		status, output := server.run(args)
		if (status == 0) != tc.ok || server.requests != 1 || !tc.ok && strings.Contains(output, memberProject) {
			t.Errorf("invalid %s status or output: %d %s", tc.action, status, output)
		}
	}
}

func requirePrivateCLIOutput(t *testing.T, file string) {
	t.Helper()
	// Windows mode bits only report the read-only attribute. Check the
	// opened object's owner and ACL there, and retain the exact Unix mode.
	saved, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	info, err := saved.Stat()
	private := validate.AllowsFile(saved, validate.PrivateFile)
	if closeErr := saved.Close(); err != nil || closeErr != nil || !private || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatal("sensitive output file is not private")
	}
}
