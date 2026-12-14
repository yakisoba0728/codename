package workcodec

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func dockerVolumeInput() DockerRevisionInput {
	return DockerRevisionInput{Application: work.ID{1}, Service: work.ID{2}, Revision: work.ID{3},
		Placement: work.ID{4}, ImageDigest: work.Digest{5}, Slot: 1, Port: 8080, Repository: "registry.example.com/team/web",
		Availability: "stateful", Volumes: []DockerVolumeInput{
			{Claim: work.ID{6}, PinnedTarget: work.ID{9}, MountPath: "/var/lib/data"},
			{Claim: work.ID{7}, PinnedTarget: work.ID{9}, MountPath: "/cache"},
		}}
}

func TestDockerVolumesAreCanonicalAndSigned(t *testing.T) {
	input := dockerVolumeInput()
	initial, canonical, err := PrepareDockerRevision(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Volumes[0], input.Volumes[1] = input.Volumes[1], input.Volumes[0]
	_, reversed, err := PrepareDockerRevision(input)
	if err != nil || !bytes.Equal(canonical, reversed) {
		t.Fatal("볼륨 입력을 마운트 경로 순으로 정규화하지 않았습니다")
	}
	decoded, err := DecodeEnvelopeInput(canonical)
	if err != nil {
		t.Fatal(err)
	}
	ensure := decoded.GetEnsureRevision()
	if ensure.GetSettings().GetAvailability() != "stateful" || len(ensure.GetVolumes()) != 2 ||
		ensure.GetVolumes()[0].GetMountPath() != "/cache" || ensure.GetVolumes()[0].GetPinnedTargetId() != (work.ID{9}).String() {
		t.Fatalf("서명 입력에 볼륨이 정규 순서로 들어가지 않았습니다: %v", ensure)
	}
	input.Volumes[0].PinnedTarget = work.ID{10}
	changed, _, err := PrepareDockerRevision(input)
	if err != nil || changed.Digest == initial.Digest {
		t.Fatal("다른 고정 대상의 서명 digest가 일치합니다")
	}
}

func TestDockerVolumesRejectNonCanonicalInput(t *testing.T) {
	for name, mutate := range map[string]func(*DockerRevisionInput){
		"duplicate claim":      func(i *DockerRevisionInput) { i.Volumes[1].Claim = i.Volumes[0].Claim },
		"duplicate mount path": func(i *DockerRevisionInput) { i.Volumes[1].MountPath = i.Volumes[0].MountPath },
		"empty claim":          func(i *DockerRevisionInput) { i.Volumes[0].Claim = work.ID{} },
		"empty pinned target":  func(i *DockerRevisionInput) { i.Volumes[0].PinnedTarget = work.ID{} },
		"empty mount path":     func(i *DockerRevisionInput) { i.Volumes[0].MountPath = "" },
	} {
		t.Run(name, func(t *testing.T) {
			input := dockerVolumeInput()
			mutate(&input)
			if _, _, err := PrepareDockerRevision(input); !errors.Is(err, ErrNonCanonical) {
				t.Fatalf("비정규 볼륨 입력을 거부하지 않았습니다: %v", err)
			}
		})
	}
}

func TestDockerVolumeCapabilityIsAdvertisedNotRequired(t *testing.T) {
	compatibility, actions := DockerCompatibility(), DockerActions()
	if !slices.Contains(compatibility.Capabilities, DockerVolumeCapability) {
		t.Fatal("볼륨 리비전 능력을 광고하지 않습니다")
	}
	for _, requirement := range actions {
		if requirement.Capability == DockerVolumeCapability {
			t.Fatal("기존 제어면의 작업 요구 능력이 바뀌었습니다")
		}
	}
}

func TestDockerTmpfsCapabilityIsAdvertisedNotRequired(t *testing.T) {
	if !slices.Contains(DockerCompatibility().Capabilities, DockerTmpfsCapability) {
		t.Fatal("tmpfs capability is not advertised")
	}
	for _, requirement := range DockerActions() {
		if requirement.Capability == DockerTmpfsCapability {
			t.Fatal("tmpfs must not become a required action capability")
		}
	}
}
