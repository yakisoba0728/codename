//go:build unix

package bootstrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func returnAPI(t *testing.T) *enrollmentAPI {
	t.Helper()
	api := newEnrollmentAPI(t)
	api.agent = map[string]any{
		"metadata": map[string]any{"uid": returnAgent, "org": org, "generation": 2},
		"spec":     map[string]any{"targetRef": api.item["targetRef"]},
		"status":   map[string]any{"phase": "Unknown", "certificateExpiresAt": "2001-01-01T00:00:00Z"},
	}
	api.placement = map[string]any{
		"metadata": map[string]any{"uid": placementID, "org": org},
		"spec":     map[string]string{"runtime": "docker", "serverRef": nodeID},
		"status":   map[string]string{"phase": "Unknown"},
	}
	return api
}

func receiptJSON(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"AgentID": returnAgent, "TargetID": placementID, "EnrollmentGeneration": 2, "TrustGeneration": 4,
		"PreviousCertificate": strings.Repeat("c", 64), "CSRDigest": strings.TrimPrefix(nodeFP, "sha256:"), "KeyID": strings.Repeat("d", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func returnArgs(path string) []string {
	return []string{"enrollment", "approve", "--enrollment-id", enrollmentID, "--target-id", nodeID,
		"--return-request-file", path, "--trust-generation", "4", "--totp-stdin", "--non-interactive"}
}

func TestExpiredNodeReturnUsesOnlyReviewedReceipt(t *testing.T) {
	api := returnAPI(t)
	f := api.login()
	receipt := receiptJSON(t)
	path := putFile(t, configDirectory(t), "return-request.json", receipt, 0o600)
	if !strings.Contains(f.run(0, approveOTP+"\n", returnArgs(path)...), `"phase":"Approved"`) {
		t.Fatal("missing return approval")
	}
	f.run(3, "", returnArgs(path)...)
	if data, err := os.ReadFile(path); err != nil || string(data) != receipt {
		t.Fatal("the node receipt was changed or consumed")
	}
	api.counts(1, 0, 1)
}

func TestExpiredNodeReturnRejectsInvalidEvidenceLocally(t *testing.T) {
	api := returnAPI(t)
	f := api.login()
	dir := configDirectory(t)
	receipt := receiptJSON(t)
	path := putFile(t, dir, "return-request.json", receipt, 0o600)
	for _, extra := range [][]string{
		{"--fingerprint", nodeFP}, {"--trust-generation", "0"}, {"--return-request-file", ""}, {"--from-stdin"},
		{"--request-file", path}, {"--step-up-file", path}, {"--step-up-stdin"},
	} {
		f.run(2, approveOTP, append(returnArgs(path), extra...)...)
	}
	f.run(3, approveOTP, append(returnArgs(path), "--trust-generation", "5")...)
	for name, value := range map[string]string{
		"invalid":       "{",
		"pending.json":  `{"SealingKey":"` + canary + `"}`,
		"extra":         strings.TrimSuffix(receipt, "}") + `,"SealingKey":"` + canary + `"}`,
		"duplicate":     strings.TrimSuffix(receipt, "}") + `,"TrustGeneration":4}`,
		"over-limit":    receipt + strings.Repeat(" ", 4096),
		"malformed-csr": strings.Replace(receipt, strings.TrimPrefix(nodeFP, "sha256:"), nodeFP, 1),
		"invalid-key":   strings.Replace(receipt, strings.Repeat("d", 64), strings.Repeat("0", 64), 1),
		"missing-agent": strings.Replace(receipt, returnAgent, "00000000-0000-0000-0000-000000000000", 1),
	} {
		f.run(2, approveOTP, returnArgs(putFile(t, dir, name, value, 0o600))...)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	f.run(2, approveOTP, returnArgs(link)...)
	f.run(2, approveOTP, returnArgs(putFile(t, dir, "public", receipt, 0o644))...)
	f.run(3, approveOTP, returnArgs(putFile(t, dir, "initial", strings.Replace(receipt, returnAgent, enrollmentID, 1), 0o600))...)
	if f.requests.Load() != 2 {
		t.Fatal("invalid return evidence reached the management API")
	}
	api.counts(0, 0, 0)
}

func TestExpiredNodeReturnChecksLiveIdentityBeforeMFA(t *testing.T) {
	for _, tc := range []struct {
		name, resource, key string
		value               any
	}{
		{"agent generation", "agent", "metadata", map[string]any{"uid": returnAgent, "org": org, "generation": 3}},
		{"agent org", "agent", "metadata", map[string]any{"uid": returnAgent, "org": nodeID, "generation": 2}},
		{"agent uid", "agent", "metadata", map[string]any{"uid": nodeID, "org": org, "generation": 2}},
		{"agent server", "agent", "spec", map[string]any{"targetRef": map[string]string{"kind": "Server", "uid": placementID}}},
		{"unexpired", "agent", "status", map[string]string{"phase": "Unknown", "certificateExpiresAt": "2199-01-01T00:00:00Z"}},
		{"missing expiry", "agent", "status", map[string]string{"phase": "Unknown"}},
		{"revoked", "agent", "status", map[string]string{"phase": "Decommissioned", "certificateExpiresAt": "2001-01-01T00:00:00Z"}},
		{"quarantined", "agent", "status", map[string]any{"phase": "Unknown", "certificateExpiresAt": "2001-01-01T00:00:00Z", "identityQuarantine": map[string]string{"incidentId": placementID}}},
		{"target uid", "placement", "metadata", map[string]string{"uid": nodeID, "org": org}},
		{"target server", "placement", "spec", map[string]string{"runtime": "docker", "serverRef": placementID}},
		{"target type", "placement", "spec", map[string]string{"runtime": "kubernetes", "clusterRef": nodeID}},
		{"retired target", "placement", "status", map[string]string{"phase": "Decommissioned"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := returnAPI(t)
			if tc.resource == "agent" {
				api.agent[tc.key] = tc.value
			} else {
				api.placement[tc.key] = tc.value
			}
			f := api.login()
			path := putFile(t, configDirectory(t), "return-request.json", receiptJSON(t), 0o600)
			if !strings.Contains(f.run(3, "", returnArgs(path)...), "E-AGENT-001") {
				t.Fatal("expected return identity refusal")
			}
			api.counts(0, 0, 0)
		})
	}
}
