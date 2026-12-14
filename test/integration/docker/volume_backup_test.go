//go:build integration

package docker_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/backup"
	"github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/domain/recovery"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/client"
)

type memoryObjects map[string][]byte

func (m memoryObjects) Put(_ context.Context, key string, value []byte) error {
	m[key] = bytes.Clone(value)
	return nil
}

func (m memoryObjects) Get(_ context.Context, key string) ([]byte, error) {
	if value, ok := m[key]; ok {
		return bytes.Clone(value), nil
	}
	return nil, os.ErrNotExist
}

type volumeRehearsal struct {
	archive  *backup.Archive
	manifest backup.Manifest
	org      work.ID
	public   ed25519.PublicKey
	recovery secretvalue.Value
	restore  *docker.VolumeRestore
}

func (r volumeRehearsal) Restore(ctx context.Context) error {
	return r.archive.RestoreVolume(ctx, r.manifest, r.manifest.Installation, r.org, r.manifest.Volume.Claim,
		r.public, r.recovery, r.restore)
}

func (r volumeRehearsal) Reclaim(ctx context.Context) error {
	return r.restore.RemoveRestoredVolume(ctx)
}

// testVolumeBackup runs the F-BAK-002/008 chain on a live pinned volume: a
// stopped snapshot encrypted and signed before upload, then a rehearsal that
// restores into a new volume, verifies it and reclaims it.
func testVolumeBackup(t *testing.T, n node, repo string, digest work.Digest) {
	t.Helper()
	in := placement(n, 40, repo, digest)
	claim, restored, kept := work.ID{41}, work.ID{42}, work.ID{43}
	in.Docker.Volumes = []runtime.DockerVolume{{ClaimID: claim, PinnedTargetID: n.target.TargetID, MountPath: "/data"}}
	apply(t, n, in)
	writer := containerID(n.ctx, n, in)
	updateVolume(t, n, writer)
	image := must(n.engine.ContainerInspect(n.ctx, writer, client.ContainerInspectOptions{})).Container.Image
	executor := must(docker.New(n.engine, in.Docker.InstallationID, n.target))
	request := docker.VolumeRequest{Placement: in, Claim: claim, Image: image}

	scratch := t.TempDir()
	check(t, os.Chmod(scratch, 0o700))
	objects := memoryObjects{}
	archive := must(backup.NewArchive(objects, scratch, 16*backup.ObjectSize))
	recipient, recoveryKey, err := backup.GenerateRecoveryKey()
	check(t, err)
	t.Cleanup(recoveryKey.Destroy)
	public, private, err := ed25519.GenerateKey(nil)
	check(t, err)
	sign := func(message []byte) ([]byte, error) { return ed25519.Sign(private, message), nil }

	snapshot := must(executor.VolumeSnapshot(request))
	created := must(archive.CreateVolume(n.ctx, snapshot, in.Docker.InstallationID, in.Docker.OrganizationID,
		time.Now(), recipient, sign))
	check(t, snapshot.Held())
	if state := must(n.engine.ContainerInspect(n.ctx, writer, client.ContainerInspectOptions{})).Container.State; state == nil || !state.Running {
		t.Fatal("백업 뒤 쓰기 컨테이너가 다시 실행되지 않음")
	}
	for key, value := range objects {
		if bytes.Contains(value, []byte("redeploy-keeps-this")) {
			t.Fatalf("평문 볼륨 내용이 저장소에 올라감: %s", key)
		}
	}
	manifest := must(archive.LoadManifest(n.ctx, created.Digest, in.Docker.InstallationID, public, recoveryKey))
	if manifest.Volume == nil || *manifest.Volume != *created.Volume {
		t.Fatalf("서명 매니페스트의 볼륨 증거 불일치: %+v", manifest.Volume)
	}

	restore := must(executor.VolumeRestore(request, restored))
	run := volumeRehearsal{archive: archive, manifest: manifest, org: in.Docker.OrganizationID,
		public: public, recovery: recoveryKey, restore: restore}
	keep := run
	keep.restore = must(executor.VolumeRestore(request, kept))
	check(t, keep.Restore(n.ctx))
	if err := keep.Restore(n.ctx); !errors.Is(err, errcode.RES002) {
		t.Fatalf("기존 복원 볼륨 덮어쓰기 거부 실패: %v", err)
	}
	check(t, keep.Reclaim(n.ctx))

	record, err := recovery.Rehearse(n.ctx, time.Now, manifest.Digest, claim, restored, run)
	check(t, err)
	if !record.Verified || !record.Reclaimed || record.Failure != "" {
		t.Fatalf("리허설 기록 불일치: %+v", record)
	}
	again := must(executor.VolumeSnapshot(request))
	if second := must(again.DumpVolume(n.ctx, &bytes.Buffer{})); second != *manifest.Volume {
		t.Fatal("새 볼륨 복원이 원본 볼륨을 바꿈")
	}
	volumes := must(n.engine.VolumeList(n.ctx, client.VolumeListOptions{}))
	for _, item := range volumes.Items {
		if item.Name == "cn-vol-"+restored.String() || item.Name == "cn-vol-"+kept.String() {
			t.Fatalf("리허설 볼륨이 회수되지 않음: %s", item.Name)
		}
	}
	in.Docker.Operation = runtime.DockerRetire
	apply(t, n, in)
}
