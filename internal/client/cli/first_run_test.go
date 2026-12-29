package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

// Exercise the command tree, generated client, private output handling, plan
// confirmation and operation stream together, without a running installation.
const (
	firstOrg         = "00000000-0000-4000-8000-000000000001"
	firstProject     = "00000000-0000-4000-8000-000000000002"
	firstEnv         = "00000000-0000-4000-8000-000000000003"
	firstServer      = "00000000-0000-4000-8000-000000000004"
	firstTarget      = "00000000-0000-4000-8000-000000000005"
	firstRegistry    = "00000000-0000-4000-8000-000000000006"
	firstGroup       = "00000000-0000-4000-8000-000000000007"
	firstApp         = "00000000-0000-4000-8000-000000000008"
	firstPlacement   = "00000000-0000-4000-8000-000000000009"
	firstGrant       = "00000000-0000-4000-8000-000000000010"
	firstPlan        = "00000000-0000-4000-8000-000000000011"
	firstOperationID = "00000000-0000-4000-8000-000000000012"
	firstRevision    = "00000000-0000-4000-8000-000000000013"
	nextRevision     = "00000000-0000-4000-8000-000000000014"
	firstArtifact    = "00000000-0000-4000-8000-000000000015"
	nextArtifact     = "00000000-0000-4000-8000-000000000016"
	firstRepo        = "registry.example.test/team/hello"
	firstImage       = firstRepo + ":v1"
	firstNow         = "2030-01-01T00:00:00Z"
	firstExpires     = "2030-01-01T00:10:00Z"
	firstPassword    = "private-test-password"
	firstCode        = "912357"
)

var (
	firstBearer  = "cdn_session_" + strings.Repeat("x", 43)
	firstToken   = "cdn_et_" + strings.Repeat("y", 43)
	firstProof   = strings.Repeat("z", 43)
	firstPin     = "sha256:" + strings.Repeat("1", 64)
	firstDigest  = "sha256:" + strings.Repeat("a", 64)
	secondDigest = "sha256:" + strings.Repeat("b", 64)
	firstETag    = "sha256:" + strings.Repeat("c", 64)
)

const (
	localManagementOrigin = "https://127.0.0.1:7400"
	localManagementCA     = "/etc/codename/management-ca.pem"
)

type firstRunSummary struct {
	Context, Next, Registry, ImageRepository, Group, Application                      string
	Server, ServerPhase, Enrollment, Target, Digest, ActiveRevision, RollbackRevision string
	RegistryGeneration                                                                int64
	ReadyReplicas                                                                     *int
}

type firstJSON = map[string]any

type firstAPI struct {
	t                                                                     *testing.T
	saved                                                                 cli.SavedContext
	opts                                                                  cli.Options
	out, log                                                              bytes.Buffer
	access, session                                                       firstJSON
	project, environment, registry                                        bool
	serverPhase, grantPhase, active, previous                             string
	group, app                                                            firstJSON
	artifacts                                                             map[string]string
	action, planPhase, operationPhase                                     string
	planned                                                               firstJSON
	applied, requests, proofs                                             []string
	confirmed, decline, totps, scopes                                     int
	wrongScope, wrongApp, stepUp, unreadableGrant, ambiguous, unavailable bool
}

func newFirstAPI(t *testing.T) *firstAPI {
	t.Helper()
	f := &firstAPI{
		t: t, saved: cli.SavedContext{Name: "team", Server: localManagementOrigin, CredentialRef: "keyring-ref"},
		access:    firstJSON{"accessProfile": "local", "adminMfaConfigured": true, "publicExposure": false, "managementOrigin": localManagementOrigin},
		session:   firstJSON{"subjectRef": firstOrg, "mfaVerified": true, "expiresAt": firstExpires},
		planPhase: "Ready", operationPhase: "Succeeded", artifacts: map[string]string{},
	}
	now, err := time.Parse(time.RFC3339, firstNow)
	if err != nil {
		t.Fatal(err)
	}
	f.opts = cli.Options{
		Stdout: &f.out, Stderr: &f.log, Contexts: f, CanPrompt: true,
		Getenv: func(string) string { return "" }, Now: func() time.Time { return now },
		LoadCredential: func(context.Context, string) (secretvalue.Value, error) {
			return secretvalue.New([]byte(firstBearer)), nil
		},
		NewClient: func(_ context.Context, link cli.Connection) (client.ClientInterface, error) {
			if link.Origin != localManagementOrigin {
				t.Fatal("wrong management origin")
			}
			return client.NewClient(link.Origin, client.WithHTTPClient(f))
		},
		SaveScope: func(_ context.Context, prev, next cli.SavedContext) error {
			if prev != f.saved || next.Organization != firstOrg || next.Project != firstProject || next.Environment != firstEnv {
				t.Fatal("unsafe context update")
			}
			f.saved = next
			f.scopes++
			return nil
		},
		ConfirmChange: func(context.Context) (bool, error) { f.confirmed++; return f.confirmed != f.decline, nil },
		ReadTOTP:      func(context.Context) (string, error) { f.totps++; return firstCode, nil },
	}
	return f
}

func (f *firstAPI) scope() {
	f.project, f.environment = true, true
	f.saved.Organization, f.saved.Project, f.saved.Environment = firstOrg, firstProject, firstEnv
}

func (f *firstAPI) Active(context.Context) (string, error) { return f.saved.Name, nil }
func (f *firstAPI) Load(_ context.Context, name string) (cli.SavedContext, error) {
	if name != f.saved.Name {
		return cli.SavedContext{}, os.ErrNotExist
	}
	return f.saved, nil
}
func (f *firstAPI) List(context.Context) ([]cli.SavedContext, error) {
	return []cli.SavedContext{f.saved}, nil
}
func (f *firstAPI) Use(context.Context, string) error {
	f.t.Fatal("unexpected context switch")
	return nil
}

func (f *firstAPI) invoke(success bool, args ...string) firstRunSummary {
	f.t.Helper()
	f.out.Reset()
	f.log.Reset()
	exit := cli.Run(f.t.Context(), append([]string{"first-run", "--lang", "en", "-o", "json"}, args...), f.opts)
	for _, secret := range []string{firstPassword, firstCode, firstBearer, firstProof, firstToken, "private-challenge"} {
		if strings.Contains(f.out.String()+f.log.String(), secret) {
			f.t.Fatal("secret in output")
		}
	}
	if (exit == 0) != success {
		f.t.Fatalf("first-run %v exit %d\n%s\n%s", args, exit, &f.out, &f.log)
	}
	var summary firstRunSummary
	if success {
		if err := json.Unmarshal(f.out.Bytes(), &summary); err != nil || summary.Context != "team" || summary.Next == "" {
			f.t.Fatalf("invalid summary %s", &f.out)
		}
	}
	return summary
}

func (f *firstAPI) Do(r *http.Request) (*http.Response, error) {
	f.t.Helper()
	path := r.URL.Path
	f.requests = append(f.requests, r.Method+" "+path)
	status, mime := http.StatusOK, "application/json"
	var body any
	switch {
	case r.Method == "GET" && strings.HasSuffix(path, "/stream"):
		mime = "application/x-ndjson"
		body = firstJSON{"kind": "end", "reason": "complete", "at": firstNow}
	case r.Method == "GET":
		body = f.read(r)
	case r.Method == "POST":
		var data firstJSON
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				f.t.Fatal(err)
			}
		}
		status, body = f.post(r, data)
	default:
		f.t.Fatalf("unexpected method %s", r.Method)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(bytes.NewReader(append(raw, '\n')))}, nil
}

func firstPage(show bool, item any) firstJSON {
	items := []any{}
	if show {
		items = append(items, item)
	}
	return firstJSON{"items": items}
}

func firstMeta(id, name string) firstJSON {
	return firstJSON{"uid": id, "org": firstOrg, "project": firstProject, "environment": firstEnv, "name": name, "generation": 1}
}

func (f *firstAPI) read(r *http.Request) any {
	p := r.URL.Path
	switch {
	case p == "/api/v1/auth/session":
		return f.session
	case p == "/api/v1/access":
		return f.access
	case strings.HasSuffix(p, "/organizations"):
		return firstPage(true, firstJSON{"kind": "Organization", "metadata": firstMeta(firstOrg, "default")})
	case strings.HasSuffix(p, "/projects"):
		item := firstJSON{"kind": "Project", "metadata": firstMeta(firstProject, "storefront")}
		if f.ambiguous {
			return firstJSON{"items": []any{item}, "nextPageToken": "next-page"}
		}
		if f.unavailable {
			return firstJSON{"items": nil}
		}
		return firstPage(f.project, item)
	case strings.HasSuffix(p, "/environments"):
		return firstPage(f.environment, firstJSON{"kind": "Environment", "metadata": firstMeta(firstEnv, "staging")})
	case strings.HasSuffix(p, "/registries"):
		return firstPage(f.registry, firstJSON{"uid": firstRegistry, "name": "images", "generation": 2, "origin": "https://registry.example.test", "repository": "team/hello"})
	case strings.HasSuffix(p, "/servers"):
		return firstPage(f.serverPhase != "", firstJSON{"kind": "Server", "metadata": firstMeta(firstServer, "node-2"),
			"spec":   firstJSON{"roles": []string{"workload"}, "network": firstJSON{"provider": "byo", "privateAddress": "10.0.0.12"}},
			"status": firstJSON{"phase": f.serverPhase}})
	case strings.HasSuffix(p, "/targets"):
		return firstPage(true, firstJSON{"kind": "Target", "metadata": firstMeta(firstTarget, "docker"),
			"spec": firstJSON{"serverRef": firstServer, "runtime": "docker"}, "status": firstJSON{"phase": "Pending"}})
	case strings.HasSuffix(p, "/enrollments"):
		return firstPage(f.grantPhase != "", f.enrollment())
	case strings.HasSuffix(p, "/enrollments/"+firstGrant):
		return f.enrollment()
	case strings.HasSuffix(p, "/operations/"+firstOperationID):
		return firstJSON{"metadata": firstJSON{"uid": firstOperationID}, "status": firstJSON{"phase": f.operationPhase}}
	default:
		return f.readApp(r)
	}
}

func (f *firstAPI) enrollment() firstJSON {
	return firstJSON{"uid": firstGrant, "targetRef": firstJSON{"uid": firstServer, "kind": "Server"}, "fingerprint": firstPin, "phase": f.grantPhase, "generation": 4, "expiresAt": firstExpires}
}

func (f *firstAPI) readApp(r *http.Request) any {
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/placement-groups"):
		return firstPage(f.group != nil, f.group)
	case strings.HasSuffix(p, "/applications"):
		if f.app != nil {
			status := firstJSON{"phase": "Pending", "placements": []any{firstJSON{"placementRef": firstPlacement, "name": "default"}}}
			if f.active != "" {
				status["phase"] = "Ready"
				status["services"] = []any{firstJSON{"name": "web", "readyReplicas": 1}}
			}
			f.app["status"] = status
		}
		return firstPage(f.app != nil, f.app)
	case strings.HasSuffix(p, "/artifacts"):
		if r.URL.Query().Get("applicationRef") != firstApp {
			f.t.Fatal("unscoped artifact lookup")
		}
		items := []any{}
		for id := range f.artifacts {
			items = append(items, f.artifact(id))
		}
		return firstJSON{"items": items}
	case strings.Contains(p, "/artifacts/"):
		return f.artifact(filepath.Base(p))
	case strings.HasSuffix(p, "/releases"):
		state := firstJSON{"placementRef": firstPlacement, "activeRevision": f.active}
		if f.previous != "" {
			state["rollbackRevision"] = f.previous
		}
		return firstPage(f.active != "", firstJSON{"kind": "Release", "metadata": firstMeta(firstOperationID, "release"),
			"status": firstJSON{"phase": "Ready", "placements": []any{state}}})
	case strings.Contains(p, "/revisions/"):
		ref := firstArtifact
		if f.active == nextRevision {
			ref = nextArtifact
		}
		return firstJSON{"kind": "Revision", "metadata": firstMeta(f.active, "revision"), "spec": firstJSON{"applicationRef": firstApp, "artifactRefs": []string{ref}}}
	default:
		f.t.Fatalf("unexpected GET %s", p)
		return nil
	}
}

func (f *firstAPI) artifact(id string) firstJSON {
	return firstJSON{"kind": "Artifact", "metadata": firstMeta(id, "hello"), "spec": firstJSON{"digest": f.artifacts[id], "platforms": []string{"linux/amd64"}}, "status": firstJSON{"phase": "Ready"}}
}

func (f *firstAPI) auth(p string, body firstJSON) (int, any) {
	switch p {
	case "/api/v1/auth/login":
		if body["account"] != "owner" || body["password"] != firstPassword {
			f.t.Fatal("login without account and password")
		}
		return 200, firstJSON{"challengeToken": "private-challenge"}
	case "/api/v1/auth/login/verify":
		if body["challengeToken"] != "private-challenge" || body["totp"] != firstCode {
			f.t.Fatal("invalid MFA response")
		}
		return 200, firstJSON{"session": f.session, "sessionToken": firstBearer}
	case "/api/v1/auth/step-up/challenge":
		f.proofs = append(f.proofs, fmt.Sprint(body["operation"]))
		if body["orgRef"] != firstOrg || body["requestDigest"] == nil {
			f.t.Fatal("missing MFA binding")
		}
		return 200, firstJSON{"challengeId": firstPlan, "expiresAt": firstExpires}
	case "/api/v1/auth/step-up/verify":
		if body["totp"] != firstCode {
			f.t.Fatal("missing fresh TOTP")
		}
		return 200, firstJSON{"proof": firstProof, "expiresAt": firstExpires}
	default:
		f.t.Fatalf("unexpected authentication request %s", p)
		return 0, nil
	}
}

func (f *firstAPI) post(r *http.Request, body firstJSON) (int, any) {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/v1/auth/") {
		return f.auth(p, body)
	}
	if r.Header.Get("Idempotency-Key") == "" {
		f.t.Fatal("missing idempotency key")
	}
	switch {
	case strings.HasSuffix(p, "/tokens"):
		if r.Header.Get("Codename-Step-Up") != firstProof || body["kind"] != "enrollment" || body["targetRef"].(firstJSON)["uid"] != firstServer {
			f.t.Fatal("unsafe issuance")
		}
		f.grantPhase = "Pending"
		if f.unreadableGrant {
			return 201, firstJSON{"token": firstToken}
		}
		return 201, firstJSON{"metadata": firstJSON{"uid": firstGrant, "expiresAt": firstExpires, "kind": "enrollment"},
			"token": firstToken, "caFingerprint": firstPin, "enrollmentURL": "https://10.0.0.11:7444"}
	case strings.HasSuffix(p, "/enrollments/"+firstGrant+"/approve"):
		if r.Header.Get("Codename-Step-Up") != firstProof || body["fingerprint"] != firstPin || body["baseGeneration"] != float64(4) {
			f.t.Fatal("unbound approval")
		}
		f.grantPhase = "Approved"
		return 200, f.enrollment()
	case strings.HasSuffix(p, "/plan"):
		return 201, f.plan(p, body)
	case p == "/api/v1/change-plans/"+firstPlan+"/apply":
		if r.Header.Get("If-Match") != "\""+firstETag+"\"" || f.stepUp && r.Header.Get("Codename-Step-Up") != firstProof {
			f.t.Fatal("apply not bound to reviewed plan")
		}
		f.apply()
		return 202, firstJSON{"metadata": firstJSON{"uid": firstOperationID}}
	default:
		f.t.Fatalf("unexpected POST %s", p)
		return 0, nil
	}
}

func (f *firstAPI) plan(path string, body firstJSON) firstJSON {
	f.planned = body
	f.action = filepath.Base(filepath.Dir(path))
	md := firstJSON{"uid": firstPlan, "org": firstOrg}
	if strings.Contains(path, "/projects/") && f.action != "projects" {
		md["project"] = firstProject
	}
	if strings.Contains(path, "/environments/") && f.action != "environments" {
		md["environment"] = firstEnv
	}
	if f.wrongScope {
		md["org"] = firstTarget
	}
	status := firstJSON{"phase": f.planPhase, "risk": "change", "digest": firstETag, "expiresAt": firstExpires}
	if f.stepUp {
		status["conditions"] = []any{firstJSON{"type": "ApplyStepUpRequired", "status": "True"}}
	}
	target := firstApp
	if f.wrongApp {
		target = firstTarget
	}
	return firstJSON{"kind": "ChangePlan", "metadata": md, "spec": firstJSON{"subjectRef": firstJSON{"kind": "Application", "uid": target}}, "status": status}
}

func (f *firstAPI) apply() {
	body := f.planned
	switch f.action {
	case "projects":
		f.project = true
	case "environments":
		f.environment = true
	case "registries":
		f.registry = true
	case "servers":
		f.serverPhase = "Pending"
	case "spec":
		doc := body["documents"].([]any)[0].(firstJSON)
		f.action = doc["kind"].(string)
		name := doc["metadata"].(firstJSON)["name"].(string)
		if body["baseGenerations"].(firstJSON)[f.action+"/"+name] != float64(0) {
			f.t.Fatal("not a create-only declaration")
		}
		if f.action == "PlacementGroup" {
			doc["metadata"] = firstMeta(firstGroup, name)
			f.group = doc
		} else {
			doc["metadata"] = firstMeta(firstApp, name)
			f.app = doc
		}
	case "artifacts":
		if body["registryRef"] != firstRegistry || body["baseGeneration"] != float64(1) {
			f.t.Fatal("wrong registry or generation")
		}
		id := firstArtifact
		if body["digest"] == secondDigest {
			id = nextArtifact
		}
		f.artifacts[id] = body["digest"].(string)
	case "releases":
		oci := body["oci"].(firstJSON)
		if oci["registryRef"] != firstRegistry {
			f.t.Fatal("wrong deployment registry")
		}
		rev := firstRevision
		if oci["digest"] == secondDigest {
			rev = nextRevision
		}
		f.previous, f.active = f.active, rev
	case "rollback":
		if body["placementRef"] != firstPlacement || body["revisionRef"] != f.previous {
			f.t.Fatal("wrong rollback target")
		}
		f.previous, f.active = f.active, f.previous
	default:
		f.t.Fatalf("unexpected apply of %s", f.action)
	}
	f.applied = append(f.applied, f.action)
}

func TestFirstRunLocalLoginAndResume(t *testing.T) {
	f := newFirstAPI(t)
	f.saved = cli.SavedContext{Name: "team"}
	f.opts.PrepareLogin = func(context.Context, string) (cli.SavedContext, error) { return f.saved, nil }
	f.opts.ReadSecret = func(_ context.Context, prompt string) ([]byte, error) {
		if prompt == "Password" {
			return []byte(firstPassword), nil
		}
		return []byte(firstCode), nil
	}
	f.opts.SaveSession = func(_ context.Context, _ cli.SavedContext, link cli.Connection, _ secretvalue.Value) error {
		if link.Origin != localManagementOrigin || link.CAFile != localManagementCA || link.SSH.Endpoint != "" {
			t.Fatal("incorrect local trust")
		}
		f.saved.Server, f.saved.CredentialRef = link.Origin, "keyring-ref"
		return nil
	}
	f.decline = 2
	f.invoke(false, "--local", "--context", "team", "--image", firstImage)
	if !slices.Equal(f.applied, []string{"projects"}) || f.scopes != 0 || f.confirmed != 2 {
		t.Fatalf("did not pause at environment\n%s\n%s", &f.out, &f.log)
	}
	f.stepUp = true
	s := f.invoke(true, "--context", "team", "--image", firstImage)
	if s.Registry != firstRegistry || s.RegistryGeneration != 2 || s.ImageRepository != firstRepo || f.scopes != 1 || f.totps != 2 || !slices.Equal(f.applied, []string{"projects", "environments", "registries"}) {
		t.Fatalf("resume %+v %v", s, f.applied)
	}
	f.invoke(true, "--image", firstImage)
	if f.scopes != 1 || len(f.applied) != 3 || f.confirmed != 5 {
		t.Fatal("already applied resources recreated")
	}
	f.opts.CanPrompt = false
	if got := f.invoke(true, "status", "--non-interactive"); got.Next != "join" || got.Registry != firstRegistry {
		t.Fatal(got)
	}
}

func TestFirstRunStopsBeforeMutation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*firstAPI)
		args []string
	}{
		{"noninteractive", func(f *firstAPI) { f.opts.CanPrompt = false }, nil},
		{"token", func(f *firstAPI) {
			f.opts.Getenv = func(key string) string {
				if key == "CODENAME_TOKEN" {
					return firstBearer
				}
				return ""
			}
		}, nil},
		{"exposed", func(f *firstAPI) { f.access["publicExposure"] = true }, nil},
		{"other-origin", func(f *firstAPI) { f.access["managementOrigin"] = "https://elsewhere.example.test" }, nil},
		{"locked", func(f *firstAPI) { f.access["writeLockReason"] = "restore" }, nil},
		{"expired", func(f *firstAPI) { f.session["expiresAt"] = firstNow }, nil},
		{"mfa", func(f *firstAPI) { f.session["mfaVerified"] = false }, nil},
		{"ambiguous", func(f *firstAPI) { f.ambiguous = true }, nil},
		{"invalid-page", func(f *firstAPI) { f.unavailable = true }, nil},
		{"wrong-scope", func(f *firstAPI) { f.wrongScope = true }, nil},
		{"approval", func(f *firstAPI) { f.planPhase = "AwaitingApproval" }, nil},
		{"yes", nil, []string{"--yes"}},
		{"scope-override", nil, []string{"--org", firstOrg}},
		{"server-override", nil, []string{"--server", localManagementOrigin}},
		{"pinned-image", nil, []string{"--image", firstRepo + "@" + firstDigest}},
		{"embedded-secret", nil, []string{"--password", firstPassword}},
		{"mixed-sources", nil, []string{"hello", "--rollback-to", firstRevision, "--digest", firstDigest}},
		{"invalid-digest", nil, []string{"hello", "--digest", firstPassword}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFirstAPI(t)
			if tc.edit != nil {
				tc.edit(f)
			}
			f.invoke(false, tc.args...)
			if len(f.applied) > 0 || f.confirmed != 0 || f.totps != 0 || f.scopes != 0 {
				t.Fatal("unexpected mutation")
			}
			if tc.name == "approval" && !strings.Contains(f.log.String(), "codename plan apply "+firstPlan) {
				t.Fatal("missing approval recovery command")
			}
		})
	}
}

func TestFirstRunSSHLoginKeepsOriginAndTrustChecks(t *testing.T) {
	f := newFirstAPI(t)
	f.saved = cli.SavedContext{Name: "team"}
	host := "ops@cp.example.test"
	origin := "https://elsewhere.example.test"
	f.opts.Getenv = func(key string) string {
		return map[string]string{"CODENAME_SERVER": origin, "CODENAME_CA_FILE": "/private/management-ca.pem"}[key]
	}
	f.opts.PrepareLogin = func(context.Context, string) (cli.SavedContext, error) { return f.saved, nil }
	f.opts.ReadSecret = func(_ context.Context, prompt string) ([]byte, error) {
		if prompt == "Password" {
			return []byte(firstPassword), nil
		}
		return []byte(firstCode), nil
	}
	f.opts.SaveSession = func(_ context.Context, _ cli.SavedContext, link cli.Connection, _ secretvalue.Value) error {
		if link.SSH.Endpoint != host || link.Origin != localManagementOrigin || link.CAFile != "" {
			t.Fatal("wrong SSH binding")
		}
		f.saved.Server, f.saved.CredentialRef, f.saved.SSH = link.Origin, "keyring-ref", link.SSH
		return nil
	}
	args := []string{"--ssh", host, "--context", "team"}
	f.invoke(false, args...)
	origin = localManagementOrigin
	f.invoke(false, append(args, "--server", "https://elsewhere.example.test")...)
	if len(f.requests) != 0 {
		t.Fatal("credentials sent to an origin override")
	}
	f.invoke(true, args...)
	if f.scopes != 1 || f.saved.SSH.Endpoint != host {
		t.Fatal("SSH login was not retained")
	}
}

func TestFirstRunHelloDeployResumeAndExactRollback(t *testing.T) {
	f := newFirstAPI(t)
	f.scope()
	f.serverPhase = "Ready"
	if s := f.invoke(true, "status"); s.Next != "prepare" {
		t.Fatal(s)
	}
	s := f.invoke(true, "hello", "--image", firstImage)
	if s.Group != firstGroup || s.Application != firstApp || s.Next != "sign" {
		t.Fatal(s)
	}
	if !slices.Equal(f.applied, []string{"registries", "PlacementGroup", "Application"}) {
		t.Fatal(f.applied)
	}
	f.decline = f.confirmed + 2
	f.invoke(false, "hello", "--digest", firstDigest)
	if f.active != "" || f.artifacts[firstArtifact] != firstDigest {
		t.Fatal("must stop before deploying")
	}
	s = f.invoke(true, "hello", "--digest", firstDigest)
	if s.Next != "ready" || s.Digest != firstDigest || s.ActiveRevision != firstRevision || s.ReadyReplicas == nil || *s.ReadyReplicas != 1 {
		t.Fatal(s)
	}
	f.invoke(true, "hello", "--digest", firstDigest)
	if len(f.applied) != 5 {
		t.Fatal("repeated submission or deployment", f.applied)
	}
	s = f.invoke(true, "hello", "--image", firstRepo+":v2", "--digest", secondDigest)
	if s.RollbackRevision != firstRevision || s.ActiveRevision != nextRevision || s.Digest != secondDigest {
		t.Fatal(s)
	}
	f.invoke(false, "hello", "--rollback-to", firstOrg)
	s = f.invoke(true, "hello", "--rollback-to", firstRevision)
	if s.ActiveRevision != firstRevision || s.Digest != firstDigest {
		t.Fatal(s)
	}
	f.invoke(true, "hello", "--rollback-to", firstRevision)
	if len(f.applied) != 8 || f.applied[7] != "rollback" {
		t.Fatal("repeat must not switch to v2", f.applied)
	}
	requests := len(f.requests)
	f.invoke(true, "status", "--non-interactive")
	for _, req := range f.requests[requests:] {
		if !strings.HasPrefix(req, "GET ") {
			t.Fatal("status mutated a resource")
		}
	}
	f.invoke(false, "hello", "--image", "other.example.test/team/hello")
	f.app["spec"].(firstJSON)["services"].(firstJSON)["web"].(firstJSON)["type"] = "worker"
	f.invoke(false, "hello", "--digest", secondDigest)
	if len(f.applied) != 8 {
		t.Fatal("conflicting declaration was changed")
	}
}

func TestFirstRunHeldOperationAndMissingScope(t *testing.T) {
	f := newFirstAPI(t)
	if s := f.invoke(true, "status"); s.Next != "profile" {
		t.Fatal(s)
	}
	f.invoke(false, "hello", "--image", firstImage)
	f.operationPhase = "Held"
	f.invoke(false, "--image", firstImage)
	if len(f.applied) != 1 || f.scopes != 0 || !strings.Contains(f.out.String()+f.log.String(), firstOperationID) {
		t.Fatalf("continued after a held operation\n%s\n%s", &f.out, &f.log)
	}
}

func TestFirstRunRechecksBindingsAndActiveImage(t *testing.T) {
	f := newFirstAPI(t)
	f.scope()
	f.serverPhase = "Ready"
	f.invoke(true, "hello", "--image", firstImage)
	f.wrongApp = true
	f.invoke(false, "hello", "--digest", firstDigest)
	if f.confirmed != 3 || len(f.applied) != 3 {
		t.Fatal("offered a change for a different app")
	}
	f.wrongApp = false
	f.invoke(true, "hello", "--digest", firstDigest)
	if got := f.invoke(true, "--image", firstImage); got.Next != "ready" || got.Digest != firstDigest {
		t.Fatal("resume did not report the live artifact", got)
	}
	f.artifacts[firstArtifact] = "bad-digest"
	f.invoke(false, "hello", "--digest", secondDigest)
	f.artifacts[firstArtifact] = firstDigest
	f.group["spec"].(firstJSON)["targetRefs"].([]any)[0].(firstJSON)["uid"] = firstTarget
	f.invoke(false, "hello", "--digest", secondDigest)
	if len(f.applied) != 5 {
		t.Fatal("changed an unexpected app or placement")
	}
}

func TestFirstRunManualFingerprintIsIndependent(t *testing.T) {
	f := newFirstAPI(t)
	f.scope()
	f.serverPhase = "Pending"
	dir := firstJoinDirectory(t)
	f.invoke(true, firstJoinArgs(dir)...)
	if !strings.Contains(f.log.String(), "work-initial public key SHA-256") {
		t.Fatal("missing public key review")
	}
	args := []string{"approve", "--join-dir", dir}
	f.invoke(false, args...)
	value := firstDigest
	f.opts.ReadConfirmation = func(prompt string) (string, error) {
		if !strings.Contains(prompt, firstTarget) || !strings.Contains(prompt, firstGrant) || strings.Contains(prompt, firstPin) {
			t.Fatal("did not ask for independent proof")
		}
		return value, nil
	}
	f.invoke(false, args...)
	value = firstPin
	f.decline = f.confirmed + 1
	f.invoke(false, args...)
	if f.totps != 1 || f.grantPhase != "Pending" {
		t.Fatal("issued a proof without a match and consent")
	}
	f.invoke(true, args...)
	if f.grantPhase != "Approved" {
		t.Fatal("manual verification did not complete")
	}
}

func firstJoinDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "work.pub"), bytes.Repeat([]byte{2}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func firstJoinArgs(dir string) []string {
	return []string{"join", "--join-dir", dir, "--private-address", "10.0.0.12", "--trust-generation", "1", "--installation-id", firstEnv}
}

func TestFirstRunJoinAndIndependentApproval(t *testing.T) {
	f := newFirstAPI(t)
	f.scope()
	dir := firstJoinDirectory(t)
	args := firstJoinArgs(dir)
	s := f.invoke(true, args...)
	if s.Target != firstTarget || s.Enrollment != firstGrant || s.Next != "approve" || f.totps != 1 || f.confirmed != 2 {
		t.Fatal(s)
	}
	for _, name := range []string{"token", "node.json", "join.json"} {
		file := filepath.Join(dir, name)
		data, err := os.ReadFile(file)
		if err != nil || (name == "token") != strings.Contains(string(data), firstToken) {
			t.Fatal("missing or mixed outputs", name, err)
		}
		if name == "node.json" && (!bytes.Contains(data, []byte(firstTarget)) || !bytes.Contains(data, []byte(firstPin))) {
			t.Fatal("unexpected node binding")
		}
	}
	reads := len(f.requests)
	f.invoke(false, args...)
	if reads != len(f.requests) {
		t.Fatal("reissue attempted despite occupied outputs")
	}
	status := firstJSON{"phase": "awaiting-result", "role": "workload", "targetId": firstTarget, "enrollmentId": firstGrant, "fingerprint": firstDigest, "requestExpiresAt": firstExpires}
	path := filepath.Join(dir, "status.json")
	approve := []string{"approve", "--join-dir", dir, "--node-status-file", path}
	writeStatus := func() {
		raw, err := json.Marshal(status)
		if err != nil || os.WriteFile(path, raw, 0o600) != nil {
			t.Fatal("status fixture")
		}
	}
	writeStatus()
	f.invoke(false, approve...)
	status["fingerprint"], status["targetId"] = firstPin, firstServer
	writeStatus()
	f.invoke(false, approve...)
	if f.totps != 1 || f.grantPhase != "Pending" {
		t.Fatal("accepted mismatched evidence")
	}
	status["targetId"] = firstTarget
	writeStatus()
	s = f.invoke(true, approve...)
	if s.Next != "start-agent" || f.grantPhase != "Approved" || f.totps != 2 || !slices.Equal(f.proofs, []string{"createToken", "approveEnrollment"}) {
		t.Fatal(s, f.proofs)
	}
	f.invoke(false, approve...)
	if f.totps != 2 {
		t.Fatal("approved twice")
	}
}

func TestFirstRunJoinRecovery(t *testing.T) {
	f := newFirstAPI(t)
	f.scope()
	f.serverPhase = "Pending"
	dir := firstJoinDirectory(t)
	args := firstJoinArgs(dir)
	f.decline = 1
	f.invoke(false, args...)
	for _, name := range []string{"token", "node.json", "join.json"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("decline left files", name)
		}
	}
	f.unreadableGrant = true
	f.invoke(false, args...)
	reads := len(f.requests)
	if info, err := os.Stat(filepath.Join(dir, "join.json")); err != nil || info.Size() != 0 {
		t.Fatal("missing reservation")
	}
	f.invoke(false, args...)
	if reads != len(f.requests) || f.totps != 1 {
		t.Fatal("retried ambiguous token issuance")
	}
	f.invoke(false, firstJoinArgs(firstJoinDirectory(t))...)
	if f.totps != 1 {
		t.Fatal("replaced pending enrollment")
	}
}
