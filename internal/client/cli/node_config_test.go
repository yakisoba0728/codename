package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/platform/validate"
)

func TestNodeConfigAccountsForGrantAndFinalNewline(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	origin := "https://enrollment.example.test:7444"
	pin := "sha256:" + strings.Repeat("a", 64)
	grant := client.TokenIssued{
		EnrollmentURL: &origin, CaFingerprint: &pin, Token: "cdn_et_example",
		Metadata: client.TokenMetadata{Kind: client.TokenMetadataKindEnrollment, ExpiresAt: now.Add(time.Minute)},
	}
	clock := func() time.Time { return now }
	node := nodeInstallConfig{Role: "edge", Edge: &validate.EdgeInstall{}}
	for range 2400 {
		node.Edge.ReservedHosts = append(node.Edge.ReservedHosts, "reserved.example.test")
	}
	body, err := node.encode(grant, clock)
	if err != nil {
		t.Fatal(err)
	}
	// Leave exactly one byte for the trailing newline, then exceed it.
	node.CA = strings.Repeat("a", config.MaxFileBytes-len(body)-1)
	body, err = node.encode(grant, clock)
	if err != nil || len(body)+1 != config.MaxFileBytes {
		t.Fatalf("maximum configuration size: %d, %v", len(body)+1, err)
	}
	node.CA += "x"
	if !node.fitsMinimumFile() {
		t.Fatal("the shorter preflight origin should still fit")
	}
	if body, err = node.encode(grant, clock); err == nil || len(body) != 0 {
		t.Fatal("oversized configuration accepted after issuance")
	}
}
