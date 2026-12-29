package attestation

import (
	"context"
	"crypto/ed25519"

	"github.com/codename-dev/codename/internal/adapters/registry"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// OCIKeys resolves the trusted public key for the approved registry binding.
type OCIKeys func(org, registry work.ID, generation work.Generation) (ed25519.PublicKey, bool)

var _ ports.OCIProofVerifier = OCIKeys(nil)

func (keys OCIKeys) VerifyOCI(job ports.SupplyJob, approval ports.OCIApproval) error {
	if keys == nil {
		return errcode.WORK001
	}
	key, ok := keys(job.Ref.Organization, job.Source.Registry, job.Source.RegistryGeneration)
	if !ok || len(key) != ed25519.PublicKeySize || len(approval.Signature) != ed25519.SignatureSize {
		return errcode.WORK001
	}
	message, err := OCIApprovalMessage(job, approval.Platforms)
	if err != nil {
		return err
	}
	if !ed25519.Verify(key, message, approval.Signature) {
		return errcode.WORK001
	}
	return nil
}

func OCIApprovalMessage(job ports.SupplyJob, platforms []string) ([]byte, error) {
	src := job.Source
	if src.Git != nil {
		return nil, errcode.REQ006
	}
	subject := work.OCIApprovalSubject{
		Organization: job.Ref.Organization, Registry: src.Registry, Generation: src.RegistryGeneration,
		Repository: src.Repository, Digest: src.Image, Platforms: platforms,
	}
	message, err := subject.SigningInput()
	if err != nil {
		return nil, errcode.REQ006
	}
	return message, nil
}

// VerifyPinned resolves the exact bytes before requesting their signed provenance.
func VerifyPinned(ctx context.Context, client *registry.Client, job ports.SupplyJob, credential secretvalue.Value,
	proof func(context.Context, registry.PinnedImage) (ports.OCIApproval, error)) (ports.OCIApproval, error) {
	if proof == nil {
		return ports.OCIApproval{}, registry.ErrReference
	}
	manifest, err := inspectSubject(ctx, client, job, credential)
	if err != nil {
		return ports.OCIApproval{}, err
	}
	return proof(ctx, manifest.Image())
}

func inspectSubject(ctx context.Context, client *registry.Client, job ports.SupplyJob, credential secretvalue.Value) (registry.PinnedManifest, error) {
	if client == nil || job.Source.Git != nil || job.Source.Repository != client.Repository() {
		return registry.PinnedManifest{}, registry.ErrReference
	}
	return client.InspectPinned(ctx, job.Source.Image, credential)
}
