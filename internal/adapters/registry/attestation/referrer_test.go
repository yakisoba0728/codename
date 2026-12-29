package attestation

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/registry"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestReadApprovalReusesVerifiedSubject(t *testing.T) {
	const (
		origin = "https://registry.example.test"
		scope  = origin + "/v2/team/app"
		index  = "application/vnd.oci.image.index.v1+json"
		image  = "application/vnd.oci.image.manifest.v1+json"
	)
	raw := []byte(fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":"sha256:%s","platform":{"os":"linux","architecture":"amd64"}}]}`, work.Digest{9}))
	job := ports.SupplyJob{Ref: ports.SupplyWorkRef{Organization: work.ID{1}}, Source: ports.DeploymentSource{
		Repository: origin + "/team/app", Registry: work.ID{2}, RegistryGeneration: 3, Image: sha256.Sum256(raw),
	}}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	proof := ports.OCIApproval{Platforms: []string{"linux/amd64"}}
	message, err := OCIApprovalMessage(job, proof.Platforms)
	if err != nil {
		t.Fatal(err)
	}
	proof.Signature = ed25519.Sign(key, message)
	annotation, err := json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}
	subject := "sha256:" + job.Source.Image.String()
	artifact := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"artifactType":%q,"config":{},"layers":[],"subject":{"digest":%q},"annotations":{%q:%q}}`,
		image, OCIArtifactType, subject, OCIAnnotation, annotation))
	digest := "sha256:" + work.Digest(sha256.Sum256(artifact)).String()
	refs := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[{"artifactType":%q,"mediaType":%q,"digest":%q,"size":%d}]}`,
		index, OCIArtifactType, image, digest, len(artifact)))
	var calls []string
	client, err := registry.New(origin, "team/app", func(_ context.Context, _, _, address string, _ map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
		calls = append(calls, address)
		switch address {
		case scope + "/manifests/" + subject:
			return 200, map[string][]string{"Content-Type": {index}}, raw, nil
		case scope + "/referrers/" + subject:
			return 200, map[string][]string{"Content-Type": {index}}, refs, nil
		case scope + "/manifests/" + digest:
			return 200, map[string][]string{"Content-Type": {image}}, artifact, nil
		}
		return 404, nil, nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	keys := func(work.ID, work.ID, work.Generation) (ed25519.PublicKey, bool) { return pub, true }
	got, err := ReadApproval(t.Context(), client, job, secretvalue.Value{}, keys)
	if err != nil || !slices.Equal(got.Signature, proof.Signature) || len(calls) != 3 {
		t.Fatalf("approval calls=%v error=%v", calls, err)
	}
}

func TestUnavailableRegistryDoesNotRejectEvidence(t *testing.T) {
	for _, status := range []int{408, 429, 503} {
		client, err := registry.New("https://registry.example.test", "team/app", func(context.Context, string, string, string, map[string][]string, []byte) (int, map[string][]string, []byte, error) {
			return status, nil, nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Platforms(t.Context(), work.Digest{1}, secretvalue.Value{})
		if !errors.Is(err, registry.ErrUnavailable) || errors.Is(err, registry.ErrManifest) {
			t.Fatalf("status %d returned %v", status, err)
		}
	}
}
