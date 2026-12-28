//go:build unix

package bootstrap

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func fleetLogin(t *testing.T, handle http.HandlerFunc) *firstLogin {
	t.Helper()
	f := newLoginFixture(t, loginResponse, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+loginToken {
			t.Error("missing administrator session")
		}
		handle(w, r)
	}))
	f.run(0, loginJSON, "login", "--context", "team", "--from-stdin", "--non-interactive")
	clear(f.env)
	f.env["CODENAME_ORG"] = org
	return f
}

func checkFleetRequest(t *testing.T, r *http.Request, want string) {
	t.Helper()
	var got, expected any
	if r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") == "" ||
		json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(got, expected) {
		t.Error("the typed fleet request did not match the reviewed JSON contract")
	}
}

func TestFleetServerCreationWithoutJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		spec string
	}{
		{"default", nil, `{"roles":["workload"],"network":{"provider":"byo"}}`},
		{"private", []string{"--private-address", "10.0.0.12", "--roles", "workload,edge"},
			`{"roles":["workload","edge"],"network":{"provider":"byo","privateAddress":"10.0.0.12"}}`},
		{"tailscale", []string{"--network", "tailscale"}, `{"roles":["workload"],"network":{"provider":"tailscale"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fleetLogin(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != nodePath+"/servers/plan" {
					t.Error("wrong server plan path")
				}
				checkFleetRequest(t, r, `{"name":"node-2","baseGeneration":0,"spec":`+tc.spec+`}`)
				_, _ = io.WriteString(w, `{"status":{"phase":"Ready"}}`)
			})
			args := []string{"server", "add", "--name", "node-2", "--dry-run", "--non-interactive"}
			f.run(0, "", append(args, tc.args...)...)
			if f.requests.Load() != 3 {
				t.Fatal("server review should only create a plan")
			}
		})
	}
}

func TestFleetOptionsRefuseAmbiguityBeforeTransport(t *testing.T) {
	f := fleetLogin(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid flags reached transport") })
	for _, args := range [][]string{
		{"server", "add", "--name", "Node-2"}, {"server", "add", "--name", "node-2", "--from-stdin"},
		{"server", "add", "--name", "node-2", "--roles", "workload,workload"},
		{"server", "add", "--name", "node-2", "--roles", "other"},
		{"server", "add", "--name", "node-2", "--private-address", "127.0.0.1"},
		{"server", "add", "--name", "node-2", "--network", "invalid"},
		{"server", "add", "--name", "node-2", "--network", "tailscale", "--join-operation", placementID},
		{"server", "remove", nodeID, "--name", "node-2", "--request-file", "body"},
		{"agent", "revoke", returnAgent, "--compromised"},
		{"agent", "revoke", returnAgent, "--server-id", nodeID, "--from-stdin"},
	} {
		f.run(2, "{}", append(args, "--dry-run")...)
	}
}

type retirementFixture struct {
	kind, name, id, resource, suffix string
	body                             string
	args                             []string
}

func (fixture retirementFixture) login(t *testing.T, generation int, phase string) *firstLogin {
	t.Helper()
	ref := nodePath + "/" + fixture.resource + "/" + fixture.id
	return fleetLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + ref:
			_, _ = fmt.Fprintf(w, `{"metadata":{"org":%q,"uid":%q,"name":%q,"generation":7},"spec":{"targetRef":{"kind":"Server","uid":%q}},"status":{"phase":%q}}`,
				org, fixture.id, fixture.name, nodeID, phase)
		case "POST " + ref + fixture.suffix:
			checkFleetRequest(t, r, fixture.body)
			_, _ = fmt.Fprintf(w, `{"metadata":{"org":%q,"uid":%q},"spec":{"subjectRef":{"uid":%q,"kind":%q}},"status":{"risk":"destructive","irreversible":true,"baseGeneration":%d,"phase":"Ready","subjectName":%q,"digest":%q,"conditions":[{"type":"ApplyStepUpRequired","status":"True"}]}}`,
				org, enrollmentID, fixture.id, fixture.kind, generation, fixture.name, nodeFP)
		case "POST /api/v1/auth/step-up/challenge":
			var intent map[string]string
			if json.NewDecoder(r.Body).Decode(&intent) != nil || intent["operation"] != "applyChangePlan" ||
				intent["orgRef"] != org || intent["targetRef"] != fixture.id || intent["requestDigest"] == "" {
				t.Error("incorrect apply proof scope")
			}
			_, _ = io.WriteString(w, `{"challengeId":"`+placementID+`","expiresAt":"2033-01-01T00:00:00Z"}`)
		case "POST /api/v1/auth/step-up/verify":
			var proof map[string]string
			if json.NewDecoder(r.Body).Decode(&proof) != nil || proof["challengeId"] != placementID || proof["totp"] != approveOTP {
				t.Error("incorrect MFA input")
			}
			_, _ = fmt.Fprintf(w, `{"proof":%q,"expiresAt":"2033-01-01T00:00:00Z"}`, approveProof)
		case "POST /api/v1/change-plans/" + enrollmentID + "/apply":
			if r.Header.Get("Codename-Step-Up") != approveProof || r.Header.Get("If-Match") != `"`+nodeFP+`"` {
				t.Error("apply did not use the reviewed digest and one-time proof")
			}
			checkFleetRequest(t, r, "{}")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"status":{"phase":"Succeeded"}}`)
		default:
			t.Error("unexpected retirement operation")
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func TestFleetRetirementUsesLiveGenerationAndConfirmation(t *testing.T) {
	for _, tc := range []retirementFixture{
		{"Server", "node-2", nodeID, "servers", "/remove/plan", `{"baseGeneration":7}`,
			[]string{"server", "remove", nodeID, "--name", "node-2"}},
		{"Agent", returnAgent, returnAgent, "agents", "/revoke/plan", `{"baseGeneration":7,"reason":"planned retirement","compromised":false}`,
			[]string{"agent", "revoke", "--agent-id", returnAgent, "--server-id", nodeID}},
		{"Agent", returnAgent, returnAgent, "agents", "/revoke/plan", `{"baseGeneration":7,"reason":"suspected node compromise","compromised":true}`,
			[]string{"agent", "revoke", returnAgent, "--server-id", nodeID, "--compromised"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			args := append(tc.args, "--non-interactive", "--no-wait")
			f := tc.login(t, 7, "Unknown")
			f.run(0, "", append(args, "--dry-run")...)
			f.run(2, "", append(args, "--yes")...)
			f.run(2, "", append(args, "--confirm", "other")...)
			if f.requests.Load() != 8 {
				t.Fatal("a dry run or unconfirmed retirement attempted MFA or apply")
			}
			apply := append(args, "--confirm", tc.name, "--totp-stdin")
			if !strings.Contains(f.run(0, approveOTP+"\n", apply...), "Succeeded") || f.requests.Load() != 13 {
				t.Fatal("confirmed retirement did not complete")
			}
			stale := tc.login(t, 8, "Unknown")
			stale.run(5, approveOTP, apply...)
			if stale.requests.Load() != 4 {
				t.Fatal("a mismatched plan attempted MFA")
			}
			retired := tc.login(t, 7, "Decommissioned")
			retired.run(5, "", append(args, "--dry-run")...)
			if retired.requests.Load() != 3 {
				t.Fatal("retired identity produced another plan")
			}
		})
	}
}
