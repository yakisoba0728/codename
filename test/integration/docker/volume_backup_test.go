//go:build integration

package docker_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/client"
)

func testVolumeBackup(t *testing.T, n node, repo string, digest work.Digest) {
	t.Helper()
	in := placement(n, 40, repo, digest)
	claim, restored := work.ID{41}, work.ID{42}
	in.Docker.Volumes = []runtime.DockerVolume{{ClaimID: claim, PinnedTargetID: n.target.TargetID, MountPath: "/data"}}
	apply(t, n, in)
	writer := containerID(n.ctx, n, in)
	updateVolume(t, n, writer)
	image := must(n.engine.ContainerInspect(n.ctx, writer, client.ContainerInspectOptions{})).Container.Image
	executor := must(docker.New(n.engine, in.Docker.InstallationID, n.target))
	request := docker.VolumeRequest{Placement: in, Claim: claim, Image: image}

	snapshot := must(executor.VolumeSnapshot(request))
	var archive bytes.Buffer
	evidence := must(snapshot.DumpVolume(n.ctx, &archive))
	check(t, snapshot.Held())
	if state := must(n.engine.ContainerInspect(n.ctx, writer, client.ContainerInspectOptions{})).Container.State; state == nil || !state.Running {
		t.Fatal("백업 뒤 쓰기 컨테이너가 다시 실행되지 않음")
	}

	restore := must(executor.VolumeRestore(request, restored))
	check(t, restore.PreflightVolume(n.ctx, bytes.NewReader(archive.Bytes()), evidence))
	check(t, restore.RestoreVolume(n.ctx, bytes.NewReader(archive.Bytes()), evidence))
	if err := restore.PreflightVolume(n.ctx, bytes.NewReader(archive.Bytes()), evidence); !errors.Is(err, errcode.RES002) {
		t.Fatalf("기존 복원 볼륨 덮어쓰기 거부 실패: %v", err)
	}
	again := must(executor.VolumeSnapshot(request))
	if second := must(again.DumpVolume(n.ctx, &bytes.Buffer{})); second != evidence {
		t.Fatal("새 볼륨 복원이 원본 볼륨을 바꿈")
	}
	check(t, restore.RemoveRestoredVolume(n.ctx))
	volumes := must(n.engine.VolumeList(n.ctx, client.VolumeListOptions{Filters: client.Filters{}.Add("name", "cn-vol-")}))
	for _, item := range volumes.Items {
		if item.Name == "cn-vol-"+restored.String() {
			t.Fatal("리허설 볼륨이 회수되지 않음")
		}
	}
	in.Docker.Operation = runtime.DockerRetire
	apply(t, n, in)
}
