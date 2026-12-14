package docker

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

func tmpfsPlacement() runtime.ResolvedPlacement {
	in := testPlacement()
	in.Docker.Volumes = []runtime.DockerVolume{{ClaimID: work.ID{11}, PinnedTargetID: in.Target.TargetID, MountPath: "/var/lib/postgresql/data"}}
	in.Docker.Tmpfs = []string{"/run/postgresql", "/tmp"}
	return in
}

func TestCreateMountsDeclaredTmpfsWithRestrictedOptions(t *testing.T) {
	in := tmpfsPlacement()
	create := mutate("POST", "/containers/create", `{"Id":"current"}`)
	create.check = func(r *http.Request) {
		var spec struct {
			User       string
			HostConfig container.HostConfig
		}
		if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
			t.Fatal(err)
		}
		const options = "rw,nosuid,nodev,noexec,mode=0700,size=64m,uid=10000,gid=10000"
		host := spec.HostConfig
		if len(host.Tmpfs) != 2 || host.Tmpfs["/run/postgresql"] != options || host.Tmpfs["/tmp"] != options {
			t.Fatalf("tmpfs 마운트가 선언과 다릅니다: %v", host.Tmpfs)
		}
		if spec.User != "10000:10000" || !host.ReadonlyRootfs || len(host.CapDrop) != 1 || host.CapDrop[0] != "ALL" ||
			len(host.Mounts) != 1 || host.Mounts[0].Type != mount.TypeVolume || host.Mounts[0].Target != "/var/lib/postgresql/data" {
			t.Fatalf("tmpfs가 기존 격리 설정이나 볼륨 마운트를 바꿨습니다: %+v", spec)
		}
	}
	e := fakeExecutor(t, create, inspectFixture(in, "current", "created", containerLabels(in)))
	if _, err := e.create(t.Context(), in, "network-id", "image-id"); err != nil {
		t.Fatal(err)
	}
}

func TestMatchesContainerRequiresDeclaredTmpfs(t *testing.T) {
	in := tmpfsPlacement()
	item := func(tmpfs map[string]string) container.InspectResponse {
		return container.InspectResponse{
			Image:  "image-id",
			Config: &container.Config{Labels: containerLabels(in)}, HostConfig: &container.HostConfig{Tmpfs: tmpfs},
			NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{"n": {NetworkID: "network-id"}}},
		}
	}
	for name, tc := range map[string]struct {
		tmpfs map[string]string
		want  bool
	}{
		"exact":    {map[string]string{"/run/postgresql": "x", "/tmp": "x"}, true},
		"missing":  {map[string]string{"/tmp": "x"}, false},
		"none":     {nil, false},
		"extra":    {map[string]string{"/run/postgresql": "x", "/tmp": "x", "/var/cache": "x"}, false},
		"swapped":  {map[string]string{"/run/postgresql": "x", "/var/cache": "x"}, false},
		"all gone": {map[string]string{}, false},
	} {
		if got := matchesContainer(item(tc.tmpfs), in, "network-id", "image-id"); got != tc.want {
			t.Errorf("%s: matchesContainer = %t, want %t", name, got, tc.want)
		}
	}
	plain := testPlacement()
	legacy := item(map[string]string{"/tmp": "x"})
	legacy.Config.Labels = containerLabels(plain)
	if matchesContainer(legacy, plain, "network-id", "image-id") {
		t.Error("an undeclared tmpfs must not match")
	}
}
