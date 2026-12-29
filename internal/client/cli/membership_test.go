package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/requestproof"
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
	requests int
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
	default:
		s.t.Fatalf("unexpected membership route %s", r.URL.Path)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func TestMemberCLIProtectsInvitationAndBindsFreshProof(t *testing.T) {
	server := &membershipServer{stepUpServer: stepUpServer{t: t}}
	file := filepath.Join(t.TempDir(), "invitation.code")
	run := func(action string, flags ...string) int {
		t.Helper()
		var output bytes.Buffer
		args := []string{"member", action, "--org-id", memberOrg, "--project-id", memberProject, "--invite-file", file, "--totp-stdin", "-o", "json"}
		status := cli.Run(t.Context(), append(args, flags...), cli.Options{Stdout: &output, Stderr: &output, Stdin: strings.NewReader("123456\n"),
			Getenv: func(key string) string {
				return map[string]string{"CODENAME_SERVER": stepUpOrigin, "CODENAME_TOKEN": "test-token"}[key]
			},
			NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
				return client.NewClient(stepUpOrigin, client.WithHTTPClient(server))
			},
		})
		if bytes.Contains(output.Bytes(), []byte(invitationCode)) || bytes.Contains(output.Bytes(), []byte(stepUpProof)) || bytes.Contains(output.Bytes(), []byte("123456")) {
			t.Fatal("invitation, proof or TOTP was printed")
		}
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
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("invitation file is not private")
	}
	if run("invite", invite...) == 0 || len(server.intents) != 1 {
		t.Fatal("occupied destination was not rejected before MFA")
	}
	if run("accept", "--invitation-id", memberInvite) != 0 || server.requests != 2 {
		t.Fatal("acceptance failed")
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if run("accept", "--invitation-id", memberInvite) == 0 || len(server.intents) != 2 {
		t.Fatal("public input was not refused before MFA")
	}
}
