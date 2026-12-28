package cli_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/registry/attestation"
	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

const ciImage = "registry.example.test/team/hello"

var ciDigest = "sha256:" + strings.Repeat("a", 64)

func ciFile(t *testing.T, path string) []byte {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func ciSigningArgs(t *testing.T, dir string) []string {
	t.Helper()
	key := filepath.Join(dir, "ci.pem")
	opts := cli.Options{Getenv: func(string) string { return "" }}
	args := []string{"artifact", "keygen", "--ci-key-file", key}
	got := invoke(t, opts, args...)
	requireStatus(t, got, 0)
	if strings.Contains(got.out+got.errout, "PRIVATE KEY") {
		t.Fatal("printed CI private key")
	}
	requireStatus(t, invoke(t, opts, args...), 2)
	return []string{"artifact", "sign", "--ci-key-file", key, "--org", orgID, "--registry-id", projectID, "--registry-generation", "7",
		"--image", ciImage + ":v1", "--digest", ciDigest, "--platform", "linux/arm64", "--platform", "linux/amd64",
		"--annotation-file", filepath.Join(dir, "approval.json"), "--trust-file", filepath.Join(dir, "trust.json"), "-o", "json"}
}

func TestOfflineCLIApprovalMatchesRegistryVerifier(t *testing.T) {
	dir := t.TempDir()
	args := ciSigningArgs(t, dir)
	options := cli.Options{Getenv: func(string) string { return "" }}
	got := invoke(t, options, args...)
	requireStatus(t, got, 0)
	var output struct {
		Subject, ArtifactType            string
		TrustFileCreated                 bool
		TrustFileSha256, PublicKeySha256 string
	}
	if json.Unmarshal([]byte(got.out), &output) != nil || output.Subject != ciImage+"@"+ciDigest ||
		output.ArtifactType != attestation.OCIArtifactType || !output.TrustFileCreated {
		t.Fatalf("missing signed subject: %s", got.out)
	}
	var annotations map[string]map[string]string
	annotation := ciFile(t, filepath.Join(dir, "approval.json"))
	if json.Unmarshal(annotation, &annotations) != nil {
		t.Fatal("invalid annotation file")
	}
	var proof ports.OCIApproval
	if json.Unmarshal([]byte(annotations["$manifest"][attestation.OCIAnnotation]), &proof) != nil ||
		!slices.Equal(proof.Platforms, []string{"linux/amd64", "linux/arm64"}) {
		t.Fatal("missing canonical platform approval")
	}
	var trust []struct {
		Organization, Registry work.ID
		Generation             work.Generation
		PublicKey              []byte
	}
	configuration := ciFile(t, filepath.Join(dir, "trust.json"))
	if json.Unmarshal(configuration, &trust) != nil || len(trust) != 1 || trust[0].Organization.String() != orgID ||
		trust[0].Registry.String() != projectID || trust[0].Generation != 7 || len(trust[0].PublicKey) != ed25519.PublicKeySize {
		t.Fatal("bad public registry trust binding")
	}
	if output.TrustFileSha256 != work.Digest(sha256.Sum256(configuration)).String() ||
		output.PublicKeySha256 != work.Digest(sha256.Sum256(trust[0].PublicKey)).String() {
		t.Fatal("installation file checksum or approval key fingerprint does not match the emitted bytes")
	}
	keys := attestation.OCIKeys(func(org, registry work.ID, generation work.Generation) (ed25519.PublicKey, bool) {
		return trust[0].PublicKey, org == trust[0].Organization && registry == trust[0].Registry && generation == trust[0].Generation
	})
	job := ports.SupplyJob{Ref: ports.SupplyWorkRef{Organization: trust[0].Organization},
		Source: ports.DeploymentSource{Registry: trust[0].Registry, RegistryGeneration: 7, Repository: "https://" + ciImage,
			Image: work.Digest(bytes.Repeat([]byte{0xaa}, 32))}}
	if err := keys.VerifyOCI(job, proof); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{string(annotation), string(configuration), got.out, got.errout} {
		if strings.Contains(value, "PRIVATE KEY") {
			t.Fatal("private material in public output")
		}
	}
	requireStatus(t, invoke(t, options, args...), 2)
	if !bytes.Equal(annotation, ciFile(t, filepath.Join(dir, "approval.json"))) {
		t.Fatal("replaced an existing approval")
	}
}

func TestOfflineCLIApprovalWithoutTrustExport(t *testing.T) {
	dir := t.TempDir()
	args := ciSigningArgs(t, dir)
	offset := slices.Index(args, "--trust-file")
	got := invoke(t, cli.Options{Getenv: func(string) string { return "" }}, slices.Delete(args, offset, offset+2)...)
	requireStatus(t, got, 0)
	var output map[string]any
	if json.Unmarshal([]byte(got.out), &output) != nil || output["trustFileCreated"] != false ||
		output["publicKeySha256"] == nil || output["trustFileSha256"] != nil {
		t.Fatalf("reported a trust export without a file: %s", got.out)
	}
	if _, err := os.Stat(filepath.Join(dir, "trust.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected trust export")
	}
}

func TestOfflineCLIApprovalNeedsExplicitScopeAndNewOutputs(t *testing.T) {
	dir := t.TempDir()
	args := ciSigningArgs(t, dir)
	opts := cli.Options{Getenv: func(name string) string {
		if name == "CODENAME_ORG" {
			return orgID
		}
		return ""
	}}
	reject := func(flags []string) {
		t.Helper()
		got := invoke(t, opts, flags...)
		requireStatus(t, got, 2)
		if _, err := os.Lstat(filepath.Join(dir, "approval.json")); !os.IsNotExist(err) {
			t.Fatal("left a partial annotation")
		}
	}
	orgFlag := slices.Index(args, "--org")
	reject(slices.Delete(slices.Clone(args), orgFlag, orgFlag+2))
	for _, extra := range [][]string{
		{"--org", zeroUUIDCI}, {"--registry-id", zeroUUIDCI}, {"--registry-generation", "0"},
		{"--context", "ignored"}, {"--server", "https://management.example.test"}, {"--environment", envID},
		{"--image", ciImage + "@sha256:" + strings.Repeat("b", 64)}, {"--digest", "sha256:" + strings.Repeat("0", 64)},
		{"--digest", "latest"}, {"--image", "hello:latest"}, {"--platform", "linux/amd64"},
		{"--output", "ndjson"}, {"--annotation-file", filepath.Join(dir, "ci.pem")}, {"--trust-file", filepath.Join(dir, "ci.pem")},
		{"--trust-file", filepath.Join(dir, "approval.json")},
	} {
		reject(append(args, extra...))
	}
	key := filepath.Join(dir, "ci.pem")
	if err := os.WriteFile(key, []byte("invalid fixture key"), 0o600); err != nil {
		t.Fatal(err)
	}
	reject(args)
}

const zeroUUIDCI = "00000000-0000-0000-0000-000000000000"
