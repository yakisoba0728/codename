package bootstrap

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func TestSignedEnsureRevisionCarriesTheMountsPinnedToItsTarget(t *testing.T) {
	target, claim := work.ID{15: 7}, work.ID{15: 8}
	volumes := postgres.DockerVolumes{Availability: "stateful",
		Mounts: []postgres.DockerStepVolume{{Claim: claim, PinnedTarget: target, MountPath: "/data"}}}
	step := postgres.DockerStep{Application: work.ID{15: 1}, Service: work.ID{15: 2}, Revision: work.ID{15: 3}, Placement: work.ID{15: 4},
		Target: target, Agent: work.ID{15: 5}, Project: work.ID{15: 6}, Environment: work.ID{15: 10}, Resource: work.ID{15: 2}, Generation: 1, Slot: 1, Replicas: 1, Repository: "example.invalid/app", ImageDigest: work.Digest{1}, Port: 8080, Volumes: volumes}
	evidence := func(step postgres.DockerStep) postgres.ManagedStepEvidence {
		return postgres.ManagedStepEvidence{Application: step.Application, Service: step.Service, Revision: step.Revision,
			Placement: step.Placement, Target: step.Target, Slot: step.Slot, Repository: step.Repository, ImageDigest: step.ImageDigest,
			Port: int32(step.Port), Volumes: step.Volumes, RuntimeSecrets: step.RuntimeSecrets}
	}
	key := ports.StepKey{OrganizationID: work.ID{15: 11}, OperationID: ports.OperationID(work.ID{15: 12}), TrustGeneration: 1}
	worker, _, err := prepareDockerInput(work.ID{15: 13}, key, step, retiredInstance{})
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := approvedDockerRevision(evidence(step))
	if err != nil || !bytes.Equal(raw, worker) {
		t.Fatalf("signer derived %x, worker prepared %x: %v", raw, worker, err)
	}
	decoded, err := agentwire.DecodeEnvelopeInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	mount := decoded.GetEnsureRevision().GetVolumes()
	if len(mount) != 1 || mount[0].GetClaimId() != claim.String() || mount[0].GetMountPath() != "/data" || mount[0].GetPinnedTargetId() != target.String() ||
		decoded.GetEnsureRevision().GetSettings().GetAvailability() != "stateful" {
		t.Fatalf("signed volumes %v, want the claim pinned to %s", mount, target)
	}

	// A mount added after the worker prepared its input no longer matches what it prepared.
	added := step
	added.Volumes.Mounts = append(append([]postgres.DockerStepVolume(nil), volumes.Mounts...),
		postgres.DockerStepVolume{Claim: work.ID{15: 9}, PinnedTarget: target, MountPath: "/cache"})
	if _, raw, err := approvedDockerRevision(evidence(added)); err != nil || bytes.Equal(raw, worker) {
		t.Fatalf("a mount added after planning kept the prepared input: %v", err)
	}

	step.Repository, step.ImageDigest, err = managedpg.Catalog()[0].PinnedImage()
	if err != nil {
		t.Fatal(err)
	}
	step.Port = managedpg.Port
	step.Volumes.Mounts[0].MountPath = managedpg.MountPath
	bindings, err := json.Marshal([]postgres.DockerSecretBinding{{Secret: work.ID{16}, Ref: work.RuntimeSecret{Key: managedpg.PasswordEnv, Version: work.ID{17}}}})
	if err != nil {
		t.Fatal(err)
	}
	step.RuntimeSecrets = postgres.DockerSecretBindings(bindings)
	worker, _, err = prepareDockerInput(work.ID{15: 13}, key, step, retiredInstance{})
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err = approvedDockerRevision(evidence(step))
	if err != nil || !bytes.Equal(raw, worker) {
		t.Fatalf("catalog worker/signer disagreement: %v", err)
	}
	decoded, err = agentwire.DecodeEnvelopeInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	revision := decoded.GetEnsureRevision()
	if len(revision.GetSecrets()) != 1 || !slices.Equal(revision.GetSettings().GetTmpfsPaths(), managedpg.ScratchPaths()) {
		t.Fatal("catalog mounts and password were not signed together")
	}
}
