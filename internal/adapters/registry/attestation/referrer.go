package attestation

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/codename-dev/codename/internal/adapters/registry"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

const (
	OCIArtifactType = work.OCIApprovalArtifactType
	OCIAnnotation   = work.OCIApprovalAnnotation
)

// ReadApproval verifies a registry referrer against the approved digest and trust key.
func ReadApproval(ctx context.Context, client *registry.Client, job ports.SupplyJob, credential secretvalue.Value,
	keys OCIKeys) (ports.OCIApproval, error) {
	if err := ctx.Err(); err != nil {
		return ports.OCIApproval{}, err
	}
	if keys == nil {
		return ports.OCIApproval{}, errcode.WORK001
	}
	if _, ok := keys(job.Ref.Organization, job.Source.Registry, job.Source.RegistryGeneration); !ok {
		return ports.OCIApproval{}, errcode.WORK001
	}
	manifest, err := inspectSubject(ctx, client, job, credential)
	if err != nil {
		return ports.OCIApproval{}, err
	}
	proof, err := loadApproval(ctx, client, manifest.Image(), credential)
	if err != nil {
		return ports.OCIApproval{}, err
	}
	if err := keys.VerifyOCI(job, proof); err != nil {
		return ports.OCIApproval{}, err
	}
	platforms, err := manifest.Platforms(ctx, credential)
	if err != nil {
		return ports.OCIApproval{}, err
	}
	claimed := slices.Clone(proof.Platforms)
	slices.Sort(claimed)
	if !slices.Equal(claimed, platforms) {
		return ports.OCIApproval{}, errcode.WORK001
	}
	return proof, nil
}

func loadApproval(ctx context.Context, client *registry.Client, image registry.PinnedImage, credential secretvalue.Value) (ports.OCIApproval, error) {
	raw, err := client.ReadReferrerManifest(ctx, image.Digest, OCIArtifactType, credential)
	if err != nil {
		return ports.OCIApproval{}, err
	}
	var manifest struct {
		ArtifactType string
		MediaType    string
		Subject      struct{ Digest string }
		Annotations  map[string]string
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.ArtifactType != OCIArtifactType ||
		manifest.MediaType != "application/vnd.oci.image.manifest.v1+json" || manifest.Subject.Digest != "sha256:"+image.Digest.String() {
		return ports.OCIApproval{}, errcode.WORK001
	}
	var proof ports.OCIApproval
	annotation := manifest.Annotations[OCIAnnotation]
	if len(annotation) > 4096 || json.Unmarshal([]byte(annotation), &proof) != nil {
		return ports.OCIApproval{}, errcode.WORK001
	}
	return proof, nil
}
