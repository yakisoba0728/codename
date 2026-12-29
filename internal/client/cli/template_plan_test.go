package cli_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/client/cli/templatecatalog"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	templateAgent  = "00000000-0000-4000-8000-000000000013"
	templateTarget = "00000000-0000-4000-8000-000000000014"
	templatePlan   = "00000000-0000-4000-8000-000000000015"
)

type templateAPI struct {
	t           *testing.T
	now         time.Time
	file, token string
	report      work.TemplateTargetReport
	actor       stepUpServer
	replies     map[string]string
	reads       int
	bodies      [][]byte
	keys        []string
	afterPlan   func()
	onConfirm   func()
	onProof     func()
}

func templateID(t *testing.T, s string) client.UID {
	t.Helper()
	id, err := work.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return client.UID(id)
}

func newTemplateAPI(t *testing.T) *templateAPI {
	t.Helper()
	org, project, env := templateID(t, formOrg), templateID(t, formProject), templateID(t, formEnv)
	plan := stepUpPlan(nil)
	plan.Kind = "ChangePlan"
	plan.Metadata = client.ScopedMetadata{Uid: templateID(t, templatePlan), Org: &org, Project: &project, Environment: &env}
	plan.Spec.SubjectRef = client.SubjectRef{Kind: "Environment", Uid: env}
	plan.Status.Phase = client.ChangePlanStatusPhaseReady
	plan.Status.ExpiresAt = templateNow.Add(time.Hour)
	plan.Status.Diff = []client.PlanDifference{{Change: "add", Path: "/Application/main"}}
	f := &templateAPI{t: t, now: templateNow, file: filepath.Join(t.TempDir(), "report.json"), token: "test-token", actor: stepUpServer{t: t, plan: plan}}
	f.report.Observation = work.TemplateTarget{
		Version: 1, Organization: work.ID(org), Installation: work.ID{3}, Agent: work.ID(templateID(t, templateAgent)), Target: work.ID(templateID(t, templateTarget)),
		Enrollment: 7, Trust: 2, Observed: templateNow, Expires: templateNow.Add(24 * time.Hour), Product: "0.2.0",
		Capabilities: []string{"docker.ensure-revision", "docker-volume-revisions", "docker-workload-tmpfs", "docker-postgresql-18"},
		Engine:       work.TemplateEngine{OS: "linux", Architecture: "amd64", CPUs: 2, MemoryBytes: 2 << 30},
	}
	f.writeReport(true)
	fp, err := f.report.Verify(templateNow)
	if err != nil {
		t.Fatal(err)
	}
	f.replies = map[string]string{
		"/agents/" + templateAgent:       `{"kind":"Agent","metadata":` + dataMetadata("worker", templateAgent) + `,"spec":{"targetRef":{"kind":"Server","uid":"` + formTarget + `"}},"status":{"phase":"Unknown","fingerprint":"` + fp + `","certificateExpiresAt":"` + f.report.Observation.Expires.Format(time.RFC3339) + `"}}`,
		"/targets/" + templateTarget:     `{"kind":"Target","metadata":` + dataMetadata("target", templateTarget) + `,"spec":{"runtime":"docker","serverRef":"` + formTarget + `"},"status":{"phase":"Unknown"}}`,
		"/servers/" + formTarget:         `{"kind":"Server","metadata":` + dataMetadata("server", formTarget) + `,"spec":{"roles":["workload"]},"status":{"phase":"Ready"}}`,
		"/placement-groups/" + formGroup: `{"kind":"PlacementGroup","metadata":` + dataMetadata("primary", formGroup) + `,"spec":{"runtime":"docker","targetRefs":[{"kind":"Server","uid":"` + formTarget + `"}]},"status":{"phase":"Unknown"}}`,
		"/projects/" + formProject + "/environments/" + formEnv + "/volume-claims/" + dataClaim: `{"kind":"VolumeClaim","metadata":` + dataMetadata("volume", dataClaim) + `,"spec":{"size":"2Gi","accessMode":"ReadWriteOnce","serverRef":"` + formTarget + `"},"status":{"phase":"Unknown"}}`,
		"/secret-refs/" + dataPassword: templateSecretResponse(dataPassword, dataVersion),
		"/secret-refs/" + templateURL:  templateSecretResponse(templateURL, dataVersion),
		"/secret-refs/" + templateKey:  templateSecretResponse(templateKey, templateKeyVersion),
	}
	return f
}

func templateSecretResponse(id, version string) string {
	return `{"kind":"SecretRef","metadata":` + dataMetadata("key", id) + `,"status":{"phase":"Ready","version":1,"observedGeneration":7,"platformGenerated":false,"purpose":"runtime","versionRef":"` + version + `"}}`
}

func (f *templateAPI) writeReport(sign bool) {
	f.t.Helper()
	if sign {
		seed := sha256.Sum256([]byte("template CLI test node only"))
		key := ed25519.NewKeyFromSeed(seed[:])
		payload, err := f.report.Observation.SigningInput()
		if err != nil {
			f.t.Fatal(err)
		}
		f.report.PublicKey = key.Public().(ed25519.PublicKey)
		f.report.Signature = ed25519.Sign(key, payload)
	}
	raw, err := json.Marshal(f.report)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.file, raw, 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *templateAPI) Do(req *http.Request) (*http.Response, error) {
	f.t.Helper()
	var data string
	code := http.StatusOK
	switch {
	case req.Method == "GET":
		f.reads++
		path := strings.TrimPrefix(req.URL.Path, dataOrgPath)
		data = f.replies[path]
		if data == "" || path == req.URL.Path || req.Header.Get("Codename-Step-Up") != "" || req.Header.Get("Idempotency-Key") != "" || req.Header.Get("Accept-Language") == "" {
			f.t.Fatalf("unexpected or unscoped read %s", req.URL.Path)
		}
	case req.Method == "POST" && req.URL.Path == dataScopePath+"/spec/plan":
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			f.t.Fatal(err)
		}
		f.bodies = append(f.bodies, raw)
		f.keys = append(f.keys, req.Header.Get("Idempotency-Key"))
		if req.Header.Get("Codename-Step-Up") != "" || f.keys[len(f.keys)-1] == "" {
			f.t.Fatal("incorrect plan headers")
		}
		if f.afterPlan != nil {
			f.afterPlan()
		}
		body, err := json.Marshal(f.actor.plan)
		if err != nil {
			f.t.Fatal(err)
		}
		code, data = http.StatusCreated, string(body)
	default:
		if strings.HasSuffix(req.URL.Path, "/apply") {
			sum := sha256.Sum256([]byte("codename-cli-apply:" + f.keys[len(f.keys)-1]))
			if req.Header.Get("Idempotency-Key") != hex.EncodeToString(sum[:]) {
				f.t.Fatal("apply key changed")
			}
		}
		return f.actor.Do(req)
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func (f *templateAPI) run(action, name string, flags ...string) (int, string, string) {
	f.t.Helper()
	args := exampleArgs(f.t, action, name)
	args = append(args, "--target-file", f.file, "--no-wait")
	args = append(args, flags...)
	var out, notes bytes.Buffer
	options := cli.Options{Stdout: &out, Stderr: &notes, Now: func() time.Time { return f.now },
		Getenv: func(k string) string {
			return map[string]string{"CODENAME_SERVER": stepUpOrigin, "CODENAME_TOKEN": f.token, "CODENAME_ORG": formOrg, "CODENAME_PROJECT": formProject, "CODENAME_ENVIRONMENT": formEnv}[k]
		},
		NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
			return client.NewClient(stepUpOrigin, client.WithHTTPClient(f))
		}}
	if f.onConfirm != nil {
		options.CanPrompt = true
		options.StdinTTY = true
		options.ConfirmChange = func(context.Context) (bool, error) { f.onConfirm(); return true, nil }
	}
	if f.onProof != nil {
		options.CanPrompt = true
		options.ReadTOTP = func(context.Context) (string, error) { f.onProof(); return "123456", nil }
	}
	exit := cli.Run(f.t.Context(), args, options)
	return exit, out.String(), notes.String()
}

func TestTemplatePlansMatchPreviewAndApplyOnlyReviewedDigest(t *testing.T) {
	for _, name := range []string{templatecatalog.PostgreSQL, templatecatalog.UptimeKuma, templatecatalog.Umami} {
		t.Run(name, func(t *testing.T) {
			f := newTemplateAPI(t)
			exit, out, notes := f.run("plan", name, "--dry-run=false", "--yes", "--idempotency-key", planKey)
			if exit != 0 || len(f.actor.applied) != 0 || len(f.bodies) != 1 || !json.Valid([]byte(out)) || !strings.Contains(notes, "template apply") || strings.Contains(notes, planKey) {
				t.Fatalf("plan failed or applied %d %s %s", exit, out, notes)
			}
			firstReads := f.reads
			checkTemplateSpec(t, f.bodies[0])
			_, preview, _ := offlineTemplate(t, templateNow, exampleArgs(t, "render", name)...)
			if !bytes.Equal(bytes.TrimSpace(f.bodies[0]), bytes.TrimSpace([]byte(preview))) {
				t.Fatalf("server plan differs from preview: %s", f.bodies[0])
			}
			exit, out, notes = f.run("apply", name, "--idempotency-key", planKey, "--plan-digest", f.actor.plan.Status.Digest, "--yes")
			if exit != 0 || len(f.actor.applied) != 1 || f.reads != firstReads*3 || len(f.bodies) != 2 || !bytes.Equal(f.bodies[0], f.bodies[1]) || f.keys[0] != planKey || f.keys[1] != planKey {
				t.Fatalf("apply did not recheck and reuse the plan %d %s %s", exit, out, notes)
			}
		})
	}
}

func TestTemplatePlanRequiresAuthenticatedCurrentNode(t *testing.T) {
	for name, change := range map[string]func(*templateAPI){
		"expired":            func(f *templateAPI) { f.now = f.now.Add(work.TemplateTargetLifetime) },
		"tampered":           func(f *templateAPI) { f.report.Observation.Engine.CPUs++; f.writeReport(false) },
		"other organization": func(f *templateAPI) { f.report.Observation.Organization = work.ID{9}; f.writeReport(true) },
		"architecture":       func(f *templateAPI) { f.report.Observation.Engine.Architecture = "arm64"; f.writeReport(true) },
		"memory":             func(f *templateAPI) { f.report.Observation.Engine.MemoryBytes = 4096; f.writeReport(true) },
		"capability": func(f *templateAPI) {
			f.report.Observation.Capabilities = f.report.Observation.Capabilities[:1]
			f.writeReport(true)
		},
		"malformed": func(f *templateAPI) {
			if err := os.WriteFile(f.file, []byte(`{"private-canary":true}`), 0600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTemplateAPI(t)
			change(f)
			exit, out, notes := f.run("apply", "postgresql", "--yes")
			if exit == 0 || f.reads != 0 || len(f.bodies) != 0 || strings.Contains(out+notes, "private-canary") {
				t.Fatal("accepted or echoed untrusted target")
			}
		})
	}
}

func TestTemplatePlanChecksEveryLiveReference(t *testing.T) {
	for _, tc := range []struct{ path, before, after string }{
		{"agents", `"generation":7`, `"generation":8`},
		{"agents", `"fingerprint":"sha256:`, `"fingerprint":"invalid:`},
		{"agents", `"Unknown"`, `"Decommissioned"`},
		{"agents", `"phase":"Unknown"`, `"phase":"Unknown","identityQuarantine":{}`},
		{"agents", formTarget, formApp},
		{"targets", `"docker"`, `"kubernetes"`},
		{"targets", formTarget, formApp},
		{"servers", `"Ready"`, `"Lost"`},
		{"servers", `"workload"`, `"builder"`},
		{"servers", `"phase":"Ready"`, `"phase":"Ready","architecture":"arm64"`},
		{"servers", `"phase":"Ready"`, `"phase":"Ready","capabilities":{"docker-volume-revisions":{"supported":false}}`},
		{"placement-groups", formTarget, formApp},
		{"volume-claims", formTarget, formApp},
		{"volume-claims", "2Gi", "512Mi"},
		{"volume-claims", formEnv, formProject},
		{"secret-refs", formProject, formEnv},
		{"secret-refs", `"runtime"`, `"backup"`},
		{"secret-refs", `"platformGenerated":false`, `"platformGenerated":true`},
		{"secret-refs", `"observedGeneration":7`, `"observedGeneration":6`},
		{"secret-refs", `,"platformGenerated":false`, ""},
	} {
		t.Run(fmt.Sprintf("%s/%s", tc.path, tc.before), func(t *testing.T) {
			f := newTemplateAPI(t)
			for path, reply := range f.replies {
				if strings.Contains(path, "/"+tc.path+"/") {
					f.replies[path] = strings.Replace(reply, tc.before, tc.after, 1)
				}
			}
			if exit, _, _ := f.run("apply", "postgresql", "--yes"); exit == 0 || len(f.bodies) != 0 || len(f.actor.applied) != 0 {
				t.Fatal("accepted invalid scope, status, version or capability")
			}
		})
	}
}
