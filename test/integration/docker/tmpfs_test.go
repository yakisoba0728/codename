//go:build integration

package docker_test

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/client"
)

// testWorkloadTmpfs proves a hardened, volume-backed workload gets exactly the signed scratch paths
// (docker-postgres-v02 ruling, runtime gap 3) and that an unchanged re-apply keeps the container.
func testWorkloadTmpfs(t *testing.T, n node, repo string, digest work.Digest) {
	t.Helper()
	in := placement(n, 44, repo, digest)
	in.Docker.Availability = "stateful"
	in.Docker.Volumes = []runtime.DockerVolume{{ClaimID: work.ID{45}, PinnedTargetID: n.target.TargetID, MountPath: "/data"}}
	in.Docker.Tmpfs = []string{"/run/postgresql", "/tmp"}
	apply(t, n, in)
	first := containerID(n.ctx, n, in)
	host := must(n.engine.ContainerInspect(n.ctx, first, client.ContainerInspectOptions{})).Container.HostConfig
	if host == nil || !host.ReadonlyRootfs || len(host.Tmpfs) != 2 {
		t.Fatalf("tmpfs 선언과 다른 호스트 설정: %+v", host)
	}
	for _, path := range in.Docker.Tmpfs {
		if host.Tmpfs[path] == "" {
			t.Fatalf("선언한 tmpfs 경로가 마운트되지 않음: %s", path)
		}
	}
	apply(t, n, in)
	if again := containerID(n.ctx, n, in); again != first {
		t.Fatal("같은 tmpfs 선언을 다시 적용했는데 컨테이너가 교체됨")
	}
	in.Docker.Operation = runtime.DockerRetire
	apply(t, n, in)
}
