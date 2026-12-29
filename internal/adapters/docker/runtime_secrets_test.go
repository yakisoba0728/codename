package docker

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/volume"
)

func TestRetireRetriesOwnedSecretWrapperAfterContainerRemoval(t *testing.T) {
	in := testPlacement()
	in.Docker.Operation = runtime.DockerRetire
	path := "/volumes/" + secretWrapperName(in)
	owned := get(path, encode(volume.Volume{Name: secretWrapperName(in), Driver: "local", Scope: "local", Labels: secretWrapperLabels(in)}))
	running := inspectFixture(in, "current", "running", containerLabels(in))
	e := fakeExecutor(t, containerList(in, "current"), running,
		mutate("POST", "/containers/current/stop", ""), inspectFixture(in, "current", "exited", containerLabels(in)),
		mutate("DELETE", "/containers/current", ""), owned, exchange{method: "DELETE", path: path, status: 500},
		get("/containers/json", "[]"), owned, mutate("DELETE", path, ""), get("/networks", "[]"))
	if err := e.retire(t.Context(), in); !errors.Is(err, errcode.WORK002) {
		t.Fatalf("볼륨 삭제 실패가 전달되지 않았습니다: %v", err)
	}
	if err := e.retire(t.Context(), in); err != nil {
		t.Fatalf("컨테이너 삭제 이후 래퍼 볼륨을 정리하지 못했습니다: %v", err)
	}
}

func TestRetireKeepsSecretWrapperWithoutMatchingOwner(t *testing.T) {
	in := testPlacement()
	path := "/volumes/" + secretWrapperName(in)
	foreign := get(path, encode(volume.Volume{Name: secretWrapperName(in), Driver: "local", Scope: "local", Labels: map[string]string{secretWrapperLabel: "true"}}))
	e := fakeExecutor(t, get("/containers/json", "[]"), foreign)
	if err := e.retire(t.Context(), in); !errors.Is(err, errcode.RES002) {
		t.Fatalf("소유권이 없는 볼륨의 정리를 거부하지 않았습니다: %v", err)
	}
}

func TestWriteSecretFrameEnforcesPayloadSize(t *testing.T) {
	var wire bytes.Buffer
	for _, size := range []int{0, work.MaxRuntimeSecretSize + 1} {
		if err := writeSecretFrame(&wire, make([]byte, size)); !errors.Is(err, errcode.RUN002) || wire.Len() != 0 {
			t.Fatalf("허용 범위 밖 크기 %d: 기록된 길이 %d, 오류 %v", size, wire.Len(), err)
		}
	}
	payload := bytes.Repeat([]byte{0xa5}, work.MaxRuntimeSecretSize)
	if err := writeSecretFrame(&wire, payload); err != nil {
		t.Fatal(err)
	}
	frame := wire.Bytes()
	if len(frame) != 4+len(payload) || binary.BigEndian.Uint32(frame[:4]) != work.MaxRuntimeSecretSize ||
		!bytes.Equal(frame[4:], payload) {
		t.Fatal("상한 크기의 시크릿 프레임에 올바른 길이와 페이로드가 기록되지 않았습니다")
	}
}

func wrapperSeedInspection(name, state, volume string, labels map[string]string) exchange {
	return get("/containers/"+name+"-seed/json", encode(map[string]any{
		"Id": "old-seed", "Name": "/" + name + "-seed",
		"Config": map[string]any{"Labels": labels, "Entrypoint": []string{"/dev/null"}},
		"State":  map[string]any{"Status": state},
		"Mounts": []map[string]string{{"Type": "volume", "Name": volume, "Destination": wrapperSeedDir}},
	}))
}

func TestWrapperRecoversOnlyItsInterruptedSeed(t *testing.T) {
	in := secretPlacement()
	name := secretWrapperName(in)
	labels := secretWrapperLabels(in)
	createConflict := exchange{method: "POST", path: "/containers/create", status: 409, body: `{"message":"name already in use"}`}
	owned := wrapperSeedInspection(name, "created", name, labels)
	remove := mutate("DELETE", "/containers/old-seed", "")
	t.Run("ensure", func(t *testing.T) {
		e := fakeExecutor(t, secretVolumeCreation(t, in), createConflict, owned, remove, secretSeedCreation(t, in),
			secretWrapperArchive(t), mutate("DELETE", "/containers/seed", ""))
		if err := e.installSecretWrapper(t.Context(), in, "image-id"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("retire", func(t *testing.T) {
		path := "/volumes/" + name
		e := fakeExecutor(t, get(path, encode(secretVolumeFixture(in))), exchange{method: "DELETE", path: path, status: 409, body: `{"message":"in use"}`},
			owned, remove, mutate("DELETE", path, ""))
		if err := e.removeSecretWrapper(t.Context(), in); err != nil {
			t.Fatal(err)
		}
	})
	for kind, inspect := range map[string]exchange{
		"running":        wrapperSeedInspection(name, "running", name, labels),
		"foreign volume": wrapperSeedInspection(name, "created", "other", labels),
		"foreign owner":  wrapperSeedInspection(name, "created", name, nil),
	} {
		t.Run(kind, func(t *testing.T) {
			e := fakeExecutor(t, secretVolumeCreation(t, in), createConflict, inspect)
			if err := e.installSecretWrapper(t.Context(), in, "image-id"); !errors.Is(err, errcode.RES002) {
				t.Fatalf("expected conflict, got %v", err)
			}
		})
	}
}

func TestInterruptedWrapperSeedDoesNotBlockObservationOrRetirement(t *testing.T) {
	in := testPlacement()
	in.RestartOrdinal, in.Docker.Operation = 3, runtime.DockerRetire
	name := secretWrapperName(in)
	list := get("/containers/json", `[{"Id":"old-seed"}]`)
	seed := wrapperSeedInspection(name, "created", name, secretWrapperLabels(in))
	byID := get("/containers/old-seed/json", seed.body)
	path := "/volumes/" + name
	e := fakeExecutor(t, list, byID, engineVersion(), list, byID, get("/containers/json", "[]"),
		get(path, encode(secretVolumeFixture(in))), exchange{method: "DELETE", path: path, status: 409},
		seed, mutate("DELETE", "/containers/old-seed", ""), mutate("DELETE", path, ""), get("/networks", "[]"),
		get("/containers/json", "[]"))
	seen, err := e.Observe(t.Context(), in.Target, in.Resource)
	if err != nil || len(seen.Docker) != 0 || seen.Ready {
		t.Fatalf("wrapper seed reported as a workload: %+v, %v", seen, err)
	}
	assertApply(t, e, in, runtime.OutcomeObserved, nil)
}
