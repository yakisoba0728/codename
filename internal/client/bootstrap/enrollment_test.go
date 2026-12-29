//go:build unix

package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
)

const (
	nodeID       = "00000000-0000-4000-8000-000000000042"
	enrollmentID = "00000000-0000-4000-8000-000000000043"
	placementID  = "00000000-0000-4000-8000-000000000044"
	returnAgent  = "00000000-0000-4000-8000-000000000045"
	nodePath     = "/api/v1/organizations/" + org
	pendingPath  = nodePath + "/enrollments/" + enrollmentID
	nodeFP       = "sha256:000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	nodeOTP      = "871924"
	approveOTP   = "098624"
	// Fixed vectors from the canonical createToken JSON and the raw
	// approveEnrollment v1 wire layout in the OpenAPI StepUpIntent schema.
	createDigest  = "sha256:82e1199344ed763374ad5ec40caa2728d60206b2f9721c9b70562f83b97d25a7"
	approveDigest = "sha256:067642764d2c6caaf0a34b81087422eb62414f8de801ba5e7e77c1aa13760456"
)

var (
	nodeToken    = "cdn_et_" + strings.Repeat("A", 43)
	issueProof   = strings.Repeat("p", 43)
	approveProof = strings.Repeat("q", 43)
)

type enrollmentAPI struct {
	t                        *testing.T
	mu                       sync.Mutex
	item                     map[string]any
	agent, placement         map[string]any
	action                   string
	grantRole                string
	proofs, issued, approved int
	rejectMFA, loseReply     bool
}

func newEnrollmentAPI(t *testing.T) *enrollmentAPI {
	return &enrollmentAPI{t: t, grantRole: "workload", item: map[string]any{
		"uid": enrollmentID, "phase": "Pending", "fingerprint": nodeFP, "generation": 3,
		"expiresAt": time.Now().UTC().Add(5 * time.Minute),
		"targetRef": map[string]string{"uid": nodeID, "kind": "Server"},
	}}
}

func (a *enrollmentAPI) login() *firstLogin {
	a.t.Helper()
	f := newLoginFixture(a.t, loginResponse, a)
	f.run(0, loginJSON, "login", "--context", "team", "--from-stdin", "--non-interactive")
	clear(f.env)
	f.env["CODENAME_ORG"] = org
	return f
}

func (a *enrollmentAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+loginToken || r.Header.Get("X-Request-ID") == "" {
		a.t.Error("missing human session or request ID")
	}
	switch r.Method + " " + r.URL.Path {
	case "GET " + nodePath + "/servers":
		_, _ = io.WriteString(w, `{"items":[{"metadata":{"uid":"00000000-0000-4000-8000-000000000040","name":"node-1"}},{"metadata":{"uid":"`+nodeID+`","name":"node-2"}}]}`)
	case "GET " + nodePath + "/targets":
		_, _ = io.WriteString(w, `{"items":[{"metadata":{"uid":"`+placementID+`"},"spec":{"serverRef":"`+nodeID+`","runtime":"docker"}}]}`)
	case "GET " + pendingPath:
		_ = json.NewEncoder(w).Encode(a.item)
	case "GET " + nodePath + "/agents/" + returnAgent:
		_ = json.NewEncoder(w).Encode(a.agent)
	case "GET " + nodePath + "/targets/" + placementID:
		_ = json.NewEncoder(w).Encode(a.placement)
	case "GET " + nodePath + "/servers/" + nodeID:
		if a.approved != 1 {
			a.t.Error("queried resources before approval")
		}
		_, _ = io.WriteString(w, `{"metadata":{"uid":"`+nodeID+`"},"status":{"phase":"Ready","metrics":{"cpuMillicores":125,"memoryBytes":8192,"diskBytes":4096,"observedAt":"2026-12-29T00:00:00Z"}}}`)
	case "POST /api/v1/auth/step-up/challenge":
		a.challenge(w, r)
	case "POST /api/v1/auth/step-up/verify":
		a.verify(w, r)
	case "POST " + nodePath + "/tokens":
		a.issue(w, r)
	case "POST " + pendingPath + "/approve":
		a.approve(w, r)
	default:
		a.t.Errorf("unexpected operation %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func (a *enrollmentAPI) challenge(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if json.NewDecoder(r.Body).Decode(&body) != nil || body["orgRef"] != org {
		a.t.Error("unbound step-up intent")
	}
	a.action = body["operation"]
	switch a.action {
	case "createToken":
		expected := createDigest
		if a.grantRole == "edge" {
			expected = "sha256:f7e18f877ef51e4c1219ca9a188941d7d7a43682c63f65f3a6c3b496a8d7117c"
		}
		if len(body) != 3 || body["requestDigest"] != expected {
			a.t.Error("step-up was not bound to the requested enrollment token")
		}
	case "approveEnrollment":
		if len(body) != 4 || body["targetRef"] != enrollmentID || body["requestDigest"] != approveDigest {
			a.t.Error("approval digest did not bind the independently checked CSR")
		}
	default:
		a.t.Error("unexpected step-up action")
	}
	a.proofs++
	_, _ = io.WriteString(w, `{"challengeId":"`+placementID+`","expiresAt":"2033-01-01T00:00:00Z"}`)
}

func (a *enrollmentAPI) verify(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	code, proof := nodeOTP, issueProof
	if a.action == "approveEnrollment" {
		code, proof = approveOTP, approveProof
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body["totp"] != code || body["challengeId"] != placementID {
		a.t.Error("incorrect step-up verification")
	}
	if a.rejectMFA {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"status":403,"code":"E-AUTH-003","detail":"`+code+`"}`)
		return
	}
	_, _ = fmt.Fprintf(w, `{"proof":%q,"expiresAt":"2033-01-01T00:00:00Z"}`, proof)
}

func (a *enrollmentAPI) issue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind       string
		Roles      []string
		TargetRef  struct{ Kind, Uid string }
		TTLSeconds int
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Kind != "enrollment" || body.TargetRef.Uid != nodeID ||
		body.TargetRef.Kind != "Server" || !slices.Equal(body.Roles, []string{a.grantRole}) || body.TTLSeconds != 600 ||
		r.Header.Get("Codename-Step-Up") != issueProof || r.Header.Get("Idempotency-Key") == "" {
		a.t.Error("invalid enrollment token request")
	}
	a.issued++
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, `{"token":%q,"metadata":{"uid":%q,"kind":"enrollment","expiresAt":"2033-01-01T00:00:00Z"},"enrollmentURL":"https://gateway.example.test:7444","caFingerprint":"sha256:%s"}`, nodeToken, enrollmentID, strings.Repeat("e", 64))
}

func (a *enrollmentAPI) approve(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["fingerprint"] != nodeFP || body["baseGeneration"] != float64(3) ||
		r.Header.Get("Codename-Step-Up") != approveProof || r.Header.Get("Idempotency-Key") == "" {
		a.t.Error("invalid approval body or proof")
	}
	a.approved++
	a.item["phase"] = "Approved"
	if a.loseReply {
		_, _ = io.WriteString(w, `{"proof":"`+approveProof+`"}`)
		return
	}
	_ = json.NewEncoder(w).Encode(a.item)
}

func (a *enrollmentAPI) counts(proofs, issued, approved int) {
	a.t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proofs != proofs || a.issued != issued || a.approved != approved {
		a.t.Fatalf("proofs / tokens / approvals %d / %d / %d, want %d / %d / %d", a.proofs, a.issued, a.approved, proofs, issued, approved)
	}
}

func approveArgs() []string {
	return []string{"enrollment", "approve", "--enrollment-id", enrollmentID, "--target-id", nodeID, "--fingerprint", nodeFP, "--totp-stdin", "--non-interactive"}
}

func TestSecondServerEnrollmentAndResources(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.login()
	if !strings.Contains(f.run(0, "", "server", "list"), nodeID) || !strings.Contains(f.run(0, "", "target", "list"), placementID) {
		t.Fatal("missing server or Docker target")
	}
	path := filepath.Join(configDirectory(t), "token")
	args := []string{"token", "create", "--org-id", org, "--kind", "enrollment", "--target-kind", "Server", "--target-id", nodeID,
		"--roles", "workload", "--ttl", "10m", "--credential-file", path, "--totp-stdin", "--non-interactive"}
	issued := f.run(0, nodeOTP+"\n", args...)
	if !strings.Contains(issued, enrollmentID) || !strings.Contains(issued, "enrollmentURL") || !strings.Contains(issued, "caFingerprint") {
		t.Fatal("missing enrollment metadata")
	}
	f.run(2, "", args...)
	a.counts(1, 1, 0)
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0o600 {
		t.Fatal("enrollment credential was not private")
	}
	token, err := os.ReadFile(path)
	defer clear(token)
	if err != nil || string(token) != nodeToken+"\n" {
		t.Fatal("invalid token file")
	}
	if !strings.Contains(f.run(0, "", "enrollment", "show", enrollmentID), nodeFP) {
		t.Fatal("missing fingerprint")
	}
	if !strings.Contains(f.run(0, approveOTP+"\n", approveArgs()...), `"phase":"Approved"`) {
		t.Fatal("missing approval response")
	}
	f.run(3, "", approveArgs()...)
	a.counts(2, 1, 1)
	result := f.run(0, "", "server", "show", nodeID)
	for _, field := range []string{`"phase":"Ready"`, `"cpuMillicores":125`, `"memoryBytes":8192`, `"diskBytes":4096`, "observedAt"} {
		if !strings.Contains(result, field) {
			t.Errorf("missing resource %s", field)
		}
	}
}

func TestEnrollmentEvidenceCheckedBeforeMFA(t *testing.T) {
	for field, value := range map[string]any{
		"uid": placementID, "phase": "Approved", "fingerprint": "sha256:" + strings.Repeat("f", 64),
		"expiresAt": "2001-01-01T00:00:00Z", "identityQuarantine": map[string]string{"incidentId": placementID},
		"targetRef": map[string]string{"kind": "Server", "uid": placementID},
	} {
		t.Run(field, func(t *testing.T) {
			a := newEnrollmentAPI(t)
			a.item[field] = value
			f := a.login()
			input := strings.NewReader(approveOTP + "\n")
			f.options.Stdin = input
			var diag strings.Builder
			f.options.Stderr = &diag
			if exit := run(t.Context(), approveArgs(), f.options, f.credentials); exit != 3 || input.Len() != len(approveOTP)+1 || !strings.Contains(diag.String(), "E-AGENT-001") {
				t.Fatal("unchecked enrollment consumed input or was not refused")
			}
			a.counts(0, 0, 0)
		})
	}
}

func TestEnrollmentRefusesMixedFlagsAndMalformedEvidence(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.login()
	path := putFile(t, configDirectory(t), "proof", approveProof+"\n", 0o600)
	for _, extra := range [][]string{
		{"--from-stdin"}, {"--request-file", "body"}, {"--step-up-file", path}, {"--step-up-stdin"},
		{"--org-id", "00000000-0000-0000-0000-000000000000"}, {"--enrollment-id", "00000000-0000-0000-0000-000000000000"},
		{"--target-id", ""}, {"--fingerprint", "sha256:1234"}, {"--fingerprint", "sha256:" + strings.Repeat("0", 64)},
		{"--fingerprint", strings.ToUpper(nodeFP)}, {"--target-kind", "Agent"},
	} {
		f.run(2, approveOTP, append(approveArgs(), extra...)...)
	}
	if _, err := os.Stat(path); err != nil || f.requests.Load() != 2 {
		t.Fatal("invalid request consumed proof or reached transport")
	}
	a.counts(0, 0, 0)
}

func TestEnrollmentDeniedAndLostApprovalResponse(t *testing.T) {
	a := newEnrollmentAPI(t)
	a.rejectMFA = true
	f := a.login()
	f.run(3, approveOTP, approveArgs()...)
	a.counts(1, 0, 0)
	a.mu.Lock()
	a.rejectMFA = false
	a.loseReply = true
	a.mu.Unlock()
	f.run(9, approveOTP, approveArgs()...)
	if !strings.Contains(f.run(0, "", "enrollment", "show", enrollmentID), `"phase":"Approved"`) {
		t.Fatal("missing committed decision")
	}
	f.run(3, approveOTP, approveArgs()...)
	a.counts(2, 0, 1)
}

func TestEnrollmentExplicitProofStillSupported(t *testing.T) {
	a := newEnrollmentAPI(t)
	f := a.login()
	path := putFile(t, configDirectory(t), "proof", approveProof+"\n", 0o600)
	f.run(0, `{"fingerprint":"`+nodeFP+`","baseGeneration":3}`, "enrollment", "approve", enrollmentID, "--from-stdin", "--step-up-file", path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("explicit one-time proof not consumed")
	}
	a.counts(0, 0, 1)
}

func TestEnrollmentPromptAndExpiryBeforeApproval(t *testing.T) {
	for _, expire := range []bool{false, true} {
		t.Run(fmt.Sprintf("expired=%v", expire), func(t *testing.T) {
			a := newEnrollmentAPI(t)
			f := a.login()
			args := []string{"enrollment", "approve", enrollmentID, "--target-id", nodeID, "--fingerprint", nodeFP}
			f.run(3, "", append(slices.Clone(args), "--non-interactive")...)
			a.counts(0, 0, 0)
			var output strings.Builder
			f.options.Stdout, f.options.Stderr = &output, &output
			wiring := f.options.cliWiring(&contextStore{dir: f.options.ConfigDir}, f.credentials, func(close func()) { t.Cleanup(close) })
			wiring.StdinTTY = true
			if exit := cli.Run(t.Context(), approveArgs(), wiring); exit != 2 {
				t.Fatal("accepted visible MFA input")
			}
			a.counts(0, 0, 0)
			now := time.Now()
			wiring.Now = func() time.Time { return now }
			wiring.ReadTOTP = func(context.Context) (string, error) {
				if expire {
					now = now.Add(time.Hour)
				}
				return approveOTP, nil
			}
			exit := cli.Run(t.Context(), args, wiring)
			f.assertSafe(output.String())
			if expire {
				if exit != 3 {
					t.Fatal("approved after expiry")
				}
				a.counts(1, 0, 0)
				return
			}
			if exit != 0 {
				t.Fatal("interactive approval failed")
			}
			a.counts(1, 0, 1)
		})
	}
}
