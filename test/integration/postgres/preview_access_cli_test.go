//go:build integration

package postgres_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Exercise the command-specific target checks and private output against the
// same group, API role and signing state as the REST assertions.
func (a *accessLab) checkPreviewCLI(t *testing.T) {
	t.Helper()
	var status server.PreviewAccessStatus
	require(t, json.Unmarshal(a.previewCLI(t, "status", nil), &status))
	if !status.CanShare || len(status.Targets) != 1 || len(status.Targets[0].Links) != 0 ||
		status.Targets[0].HeadSha != a.input.HeadSha || status.Targets[0].Generation != a.input.Generation {
		t.Fatal("CLI preview target differs from REST")
	}
	open := a.cliTicket(t, "open", nil)
	input := server.PreviewShareInput{Number: a.input.Number, HeadSha: a.input.HeadSha, Generation: a.input.Generation, TtlSeconds: 600}
	share := a.cliTicket(t, "share", a.proof(t, "sharePreview", input), "--ttl-seconds", "600")
	if open.Kind != previewaccess.Member || share.Kind != previewaccess.Share || open.ID == share.ID {
		t.Fatal("CLI ticket scope mismatch")
	}
	revoke := server.PreviewRevokeInput{Number: a.input.Number, Generation: a.input.Generation, HeadSha: a.input.HeadSha, LinkRef: server.UID(share.ID)}
	out := a.previewCLI(t, "revoke", a.proof(t, "revokePreview", revoke), "--link-id", share.ID.String())
	var reply server.RevokedPreviewAccess
	require(t, json.Unmarshal(out, &reply))
	snapshot := a.state(t)
	_, allowed := snapshot.Allows(open, time.Now())
	if work.ID(reply.Id) != share.ID || reply.RevokedAt.IsZero() || !allowed || !slices.Contains(snapshot.Revoked, share.ID) {
		t.Fatal("CLI revocation did not isolate the selected link")
	}
}

func (a *accessLab) cliTicket(t *testing.T, action string, headers map[string]string, extra ...string) previewaccess.Ticket {
	t.Helper()
	file := filepath.Join(t.TempDir(), "preview.url")
	out := a.previewCLI(t, action, headers, append(extra, "--link-file", file)...)
	var receipt struct {
		ID   server.UID
		Host string
	}
	require(t, json.Unmarshal(out, &receipt))
	raw, err := os.ReadFile(file)
	require(t, err)
	token, ok := strings.CutPrefix(strings.TrimSuffix(string(raw), "\n"), "https://"+receipt.Host+previewaccess.ExchangePath+"#")
	if !ok || len(token) == 0 || bytes.Contains(out, []byte(token)) {
		t.Fatal("preview URL must be available only in the private output")
	}
	ticket, err := previewaccess.VerifyTicket(token, a.key, time.Now())
	require(t, err)
	if _, allowed := a.state(t).Allows(ticket, time.Now()); !allowed || work.ID(receipt.ID) != ticket.ID || receipt.Host != ticket.Candidate.Host {
		t.Fatal("CLI preview receipt and authorized ticket differ")
	}
	return ticket
}

func (a *accessLab) previewCLI(t *testing.T, action string, headers map[string]string, extra ...string) []byte {
	t.Helper()
	args := []string{"preview", action, "--org-id", a.org.String(), "--project-id", a.project.String(), "--preview-group-id", a.scope.Group.String(), "-o", "json"}
	if action != "status" {
		if headers == nil {
			headers = previewHeaders()
		}
		args = append(args, "--number", strconv.Itoa(a.input.Number), "--generation", strconv.FormatInt(a.input.Generation, 10),
			"--head-sha", a.input.HeadSha, "--idempotency-key", headers["Idempotency-Key"])
	}
	proof := headers["Codename-Step-Up"]
	if proof != "" {
		args = append(args, "--step-up-stdin")
	}
	var stdout, stderr bytes.Buffer
	opts := a.api.cliOptions(a.bearer, strings.NewReader(proof), &stdout, &stderr)
	exit := cli.Run(a.ctx, append(args, extra...), opts)
	if exit != 0 || stderr.Len() != 0 || proof != "" && strings.Contains(stdout.String(), proof) {
		t.Fatalf("preview %s failed output checks (exit %d)", action, exit)
	}
	return stdout.Bytes()
}
