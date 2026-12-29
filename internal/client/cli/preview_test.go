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
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/requestproof"
)

const previewHost = "pr-17-web-preview.preview.example.test"
const previewEndpoint = "/api/v1/organizations/" + memberOrg + "/projects/" + memberProject + "/preview-groups/" + memberUser + "/access"

var testPreviewCode = strings.Repeat("a", 64) + "." + strings.Repeat("z", 86)
var testPreviewSHA = strings.Repeat("d", 40)

type previewAPI struct {
	stepUpServer
	now        time.Time
	issuedHost string
	posts      int
	readonly   bool
}

func (s *previewAPI) Do(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/auth/step-up/") {
		return s.stepUpServer.Do(r)
	}
	var data any
	target := map[string]any{"host": previewHost, "number": 17, "generation": 3, "headSha": testPreviewSHA, "expiresAt": s.now.Add(2 * time.Hour),
		"applicationRef": memberInvite, "environmentRef": memberOrg, "links": []any{}}
	switch r.URL.Path {
	case previewEndpoint:
		data = map[string]any{"zone": "preview.example.test", "canShare": !s.readonly, "projectRef": memberProject, "groupRef": memberUser, "targets": []any{target}}
	case previewEndpoint + "/open", previewEndpoint + "/share", previewEndpoint + "/revoke":
		s.posts++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		var input client.PreviewOpenInput
		if r.Method != "POST" || r.Header.Get("Idempotency-Key") == "" || json.Unmarshal(body, &input) != nil || input.Number != 17 || input.Generation != 3 || input.HeadSha != testPreviewSHA {
			s.t.Fatal("invalid preview request")
		}
		exchange := s.now.Add(60 * time.Second)
		if r.URL.Path != previewEndpoint+"/open" {
			s.checkPreviewProof(r, body)
			exchange = s.now.Add(time.Hour)
		}
		if r.URL.Path == previewEndpoint+"/revoke" {
			data = map[string]any{"id": memberInvite, "revokedAt": s.now}
		} else {
			data = map[string]any{"id": memberInvite, "groupRef": memberUser, "projectRef": memberProject, "environmentRef": memberOrg, "number": 17, "generation": 3,
				"headSha": testPreviewSHA, "host": s.issuedHost, "token": testPreviewCode, "exchangeBefore": exchange, "expiresAt": s.now.Add(time.Hour)}
		}
	default:
		s.t.Fatal("unexpected API request")
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
}

func (s *previewAPI) checkPreviewProof(r *http.Request, body []byte) {
	s.t.Helper()
	if r.Header.Get("Codename-Step-Up") != stepUpProof || len(s.intents) == 0 {
		s.t.Fatal("missing step up")
	}
	intent := s.intents[len(s.intents)-1]
	digest, err := requestproof.Digest(body)
	if err != nil || intent.RequestDigest == nil || *intent.RequestDigest != "sha256:"+digest.String() || intent.OrgRef == nil ||
		intent.OrgRef.String() != memberOrg || intent.ProjectRef == nil || intent.ProjectRef.String() != memberProject || intent.TargetRef == nil || intent.TargetRef.String() != memberUser ||
		string(intent.Operation) != strings.TrimPrefix(r.URL.Path, previewEndpoint+"/")+"Preview" {
		s.t.Fatal("wrong action binding")
	}
}

func (s *previewAPI) run(action string, extra ...string) int {
	s.t.Helper()
	args := []string{"preview", action, "--org-id", memberOrg, "--project-id", memberProject, "--preview-group-id", memberUser, "-o", "json"}
	if action != "status" {
		args = append(args, "--number", "17", "--generation", "3", "--head-sha", testPreviewSHA)
	}
	if action == "share" || action == "revoke" {
		args = append(args, "--totp-stdin")
	}
	var output bytes.Buffer
	result := cli.Run(s.t.Context(), append(args, extra...), cli.Options{Stdout: &output, Stderr: &output, Stdin: strings.NewReader("123456\n"),
		Now: func() time.Time { return s.now },
		Getenv: func(key string) string {
			return map[string]string{"CODENAME_SERVER": stepUpOrigin, "CODENAME_TOKEN": "test-token"}[key]
		},
		NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
			return client.NewClient(stepUpOrigin, client.WithHTTPClient(s))
		},
	})
	for _, secret := range []string{testPreviewCode, "#" + testPreviewCode, stepUpProof, "123456"} {
		if strings.Contains(output.String(), secret) {
			s.t.Fatal("sensitive output")
		}
	}
	if result == 0 && action != "revoke" && !strings.Contains(output.String(), previewHost) {
		s.t.Fatal("missing preview metadata")
	}
	return result
}

func TestPreviewCLI(t *testing.T) {
	api := &previewAPI{stepUpServer: stepUpServer{t: t}, issuedHost: previewHost, now: time.Unix(1800000000, 0)}
	if api.run("status") != 0 {
		t.Fatal("status failed")
	}
	for _, action := range []string{"open", "share"} {
		file := filepath.Join(t.TempDir(), "preview.url")
		if api.run(action, "--link-file", file) != 0 {
			t.Fatalf("%s failed", action)
		}
		raw, err := os.ReadFile(file)
		if err != nil || string(raw) != "https://"+previewHost+previewaccess.ExchangePath+"#"+testPreviewCode+"\n" {
			t.Fatal("unexpected link")
		}
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal("non-private file")
		}
		if api.run(action, "--link-file", file) == 0 {
			t.Fatal("overwrote existing file")
		}
	}
	if api.run("revoke", "--link-id", memberInvite) != 0 || len(api.intents) != 2 || api.posts != 3 {
		t.Fatal("withdrawal failed")
	}
	file := filepath.Join(t.TempDir(), "preview.url")
	api.issuedHost = "pr-18-web-preview.preview.example.test"
	if api.run("open", "--link-file", file) == 0 {
		t.Fatal("host mismatch")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("failed request left a file")
	}
	api.readonly = true
	if api.run("share", "--link-file", file) == 0 || api.run("share", "--ttl-seconds", "604801", "--link-file", file) == 0 || api.posts != 4 || len(api.intents) != 2 {
		t.Fatal("reader tried to share")
	}
}

func TestPreviewRejectsLongerGrant(t *testing.T) {
	api := &previewAPI{stepUpServer: stepUpServer{t: t}, issuedHost: previewHost, now: time.Unix(1800000000, 0)}
	file := filepath.Join(t.TempDir(), "preview.url")
	if api.run("share", "--link-file", file, "--ttl-seconds", "30") == 0 || api.posts != 1 {
		t.Fatal("unexpected share lifetime accepted")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("failed request left a file")
	}
}
