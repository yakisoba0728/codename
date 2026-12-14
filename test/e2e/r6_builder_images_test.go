//go:build linux && integration

package e2e

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/codename-dev/codename/internal/adapters/buildkit"
)

const r6DockerHost = "unix:///var/run/docker.sock"

var r6BuilderImages = [...]string{buildkit.Image, buildkit.NetworkImage}

// Check the source daemon before starting any lab resources. The isolated builder
// still loads and inspects the same pins when its own socket is ready.
func requireR6BuilderHost(t *testing.T, ctx context.Context) *client.Client {
	t.Helper()
	docker, err := client.New(client.WithHost(r6DockerHost))
	require(t, err)
	t.Cleanup(func() { require(t, docker.Close()) })
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	require(t, checkR6BuilderImages(func(reference string) error {
		_, err := docker.ImageInspect(probe, reference)
		return err
	}))
	return docker
}

func checkR6BuilderImages(inspect func(string) error) error {
	var missing []string
	var failures []error
	for _, reference := range r6BuilderImages {
		err := inspect(reference)
		switch {
		case errdefs.IsNotFound(err):
			missing = append(missing, reference)
		case err != nil:
			failures = append(failures, fmt.Errorf("빌더 이미지 조회 실패 (%s, %s): %w", r6DockerHost, reference, err))
		}
	}
	if len(missing) != 0 {
		failures = append(failures, fmt.Errorf("호스트 Docker(%s)에 고정 빌더 이미지 누락: %s. "+
			"tools/versions.lock 기준으로 미리 적재하세요 (로컬 Docker에서 수동 준비: scripts/lab/prepare-runner images buildkit docker)",
			r6DockerHost, strings.Join(missing, ", ")))
	}
	return errors.Join(failures...)
}

func TestR6BuilderImagePreflight(t *testing.T) {
	for _, tc := range []struct {
		name       string
		build, net error
		missing    []string
	}{
		{name: "ready"},
		{name: "buildkit", build: errdefs.ErrNotFound, missing: []string{buildkit.Image}},
		{name: "dind", net: errdefs.ErrNotFound, missing: []string{buildkit.NetworkImage}},
		{name: "both", build: errdefs.ErrNotFound, net: errdefs.ErrNotFound, missing: []string{buildkit.Image, buildkit.NetworkImage}},
		{name: "daemon", build: errdefs.ErrPermissionDenied},
		{name: "mixed", build: errdefs.ErrPermissionDenied, net: errdefs.ErrNotFound, missing: []string{buildkit.NetworkImage}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var inspected []string
			err := checkR6BuilderImages(func(reference string) error {
				inspected = append(inspected, reference)
				if reference == buildkit.Image {
					return tc.build
				}
				return tc.net
			})
			if !slices.Equal(inspected, []string{buildkit.Image, buildkit.NetworkImage}) {
				t.Fatalf("inspected %v", inspected)
			}
			if tc.build == nil && tc.net == nil {
				require(t, err)
				return
			}
			if err == nil || !strings.Contains(err.Error(), r6DockerHost) {
				t.Fatalf("missing source daemon diagnostic: %v", err)
			}
			if errors.Is(err, errdefs.ErrPermissionDenied) != errors.Is(tc.build, errdefs.ErrPermissionDenied) {
				t.Fatalf("unexpected daemon error: %v", err)
			}
			if strings.Contains(err.Error(), "scripts/lab/prepare-runner images buildkit docker") != (len(tc.missing) > 0) {
				t.Fatalf("unexpected preparation hint: %v", err)
			}
			if len(tc.missing) != 0 && !strings.Contains(err.Error(), "이미지 누락: "+strings.Join(tc.missing, ", ")+".") {
				t.Fatalf("want only missing references %v: %v", tc.missing, err)
			}
		})
	}
}
