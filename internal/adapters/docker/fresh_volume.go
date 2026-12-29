package docker

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"time"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

const freshVolumeLabel = "codename.example/initialization"

// Docker VolumeCreate can silently return an existing volume. A new, random
// label is checked on both create and compensation. Even an existing volume
// with otherwise identical ownership must not be written or reclaimed.
type freshVolume struct {
	placement runtime.ResolvedPlacement
	claim     work.ID
	nonce     string
}

func (v freshVolume) matches(item volume.Volume) bool {
	return v.nonce != "" && item.Labels[freshVolumeLabel] == v.nonce &&
		validVolume(item, v.placement, volumeName(v.claim), runtime.DockerVolume{ClaimID: v.claim})
}

func (e *Executor) populateFreshVolume(ctx context.Context, v freshVolume, populate func() error) error {
	if v.nonce == "" {
		return policy()
	}
	labels := volumeLabels(v.placement, v.claim)
	labels[freshVolumeLabel] = v.nonce
	result, err := e.engine.VolumeCreate(ctx, client.VolumeCreateOptions{Name: volumeName(v.claim), Driver: "local", Labels: labels})
	if err != nil {
		return unknown(ctx)
	}
	if !v.matches(result.Volume) {
		return conflict()
	}
	if err = populate(); err == nil {
		err = e.commitFreshVolume(ctx, result.Volume)
	}
	if err == nil {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	return errors.Join(err, e.removeFreshVolume(cleanup, v))
}

func readyFile(item volume.Volume) string {
	digest := sha256.Sum256([]byte(item.Name + "\x00" + item.Labels[freshVolumeLabel]))
	return "volume-" + work.Digest(digest).String() + ".ready"
}

// The agent lock serializes population and use. A crash before completion
// leaves the volume unmountable by subsequent releases, never partially live.
func (e *Executor) readyVolume(item volume.Volume) bool {
	if _, ok := item.Labels[freshVolumeLabel]; !ok {
		return true
	}
	root, err := os.OpenRoot(e.stateDir)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	file, info, err := validate.OpenRegular(root, readyFile(item))
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 3))
	return err == nil && string(data) == "ok" && info.Mode().Perm() == 0o600 && validate.OwnedByRootOrUser(info)
}

func (e *Executor) commitFreshVolume(ctx context.Context, item volume.Volume) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(e.stateDir)
	if err != nil {
		return unknown(ctx)
	}
	defer func() { _ = root.Close() }()
	file, err := root.OpenFile(readyFile(item), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return unknown(ctx)
	}
	_, writeErr := file.WriteString("ok")
	if errors.Join(writeErr, file.Sync(), file.Close()) != nil {
		return unknown(ctx)
	}
	dir, err := root.Open(".")
	if err != nil {
		return unknown(ctx)
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (e *Executor) removeFreshVolume(ctx context.Context, v freshVolume) error {
	name := volumeName(v.claim)
	list, err := e.engine.VolumeList(ctx, client.VolumeListOptions{Filters: client.Filters{}.Add("name", "^"+name+"$")})
	if err != nil || len(list.Warnings) != 0 {
		return unknown(ctx)
	}
	if len(list.Items) == 0 {
		return nil
	}
	if len(list.Items) != 1 || !v.matches(list.Items[0]) {
		return conflict()
	}
	if _, err = e.engine.VolumeRemove(ctx, name, client.VolumeRemoveOptions{}); err != nil {
		return removal(ctx, err)
	}
	root, err := os.OpenRoot(e.stateDir)
	if err != nil {
		return unknown(ctx)
	}
	defer func() { _ = root.Close() }()
	if err = root.Remove(readyFile(list.Items[0])); err != nil && !errors.Is(err, os.ErrNotExist) {
		return unknown(ctx)
	}
	return nil
}
