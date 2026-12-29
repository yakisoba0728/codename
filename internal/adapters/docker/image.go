package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

func (e *Executor) resolveImage(ctx context.Context, ref string) (string, error) {
	return e.resolveImageWith(ctx, ref, false, func() error { return e.pullImage(ctx, ref, client.ImagePullOptions{}) })
}

func (e *Executor) resolveRevisionImage(ctx context.Context, input runtime.ResolvedPlacement, credential secretvalue.Value) (string, error) {
	ref := imageReference(input)
	managed := runtime.ManagedPostgreSQL(input)
	if input.Docker.Pull.Version == (runtime.ID{}) {
		return e.resolveImageWith(ctx, ref, managed, func() error { return e.pullImage(ctx, ref, client.ImagePullOptions{}) })
	}
	if err := credential.Reveal(func(raw []byte) error {
		_, err := validate.ParseRegistryCredential(raw)
		return err
	}); err != nil {
		return "", errcode.RUN002
	}
	return e.resolveImageWith(ctx, ref, managed, func() error { return e.loadRegistryImage(ctx, ref, credential) })
}

func (e *Executor) resolveImageWith(ctx context.Context, ref string, managed bool, fetch func() error) (string, error) {
	if ctx.Err() != nil {
		return "", unknown(ctx)
	}
	image, err := e.engine.ImageInspect(ctx, ref)
	if errdefs.IsNotFound(err) && ctx.Err() == nil {
		if err := fetch(); err != nil {
			return "", err
		}
		if ctx.Err() != nil {
			return "", unknown(ctx)
		}
		image, err = e.engine.ImageInspect(ctx, ref)
	}
	if err != nil || ctx.Err() != nil {
		return "", unknown(ctx)
	}
	if image.ID == "" || !matchesImageDigest(image.RepoDigests, ref) ||
		image.Os != "linux" || image.Config == nil || !approvedImageVolumes(image.Config.Volumes, managed) {
		return "", policy()
	}
	return image.ID, nil
}

func (e *Executor) pullImage(ctx context.Context, ref string, options client.ImagePullOptions) error {
	stream, err := e.engine.ImagePull(ctx, ref, options)
	if err == nil {
		err = stream.Wait(ctx)
	}
	if err == nil && ctx.Err() == nil {
		return nil
	}
	var detail *jsonstream.Error
	if ctx.Err() == nil && errors.As(err, &detail) {
		switch detail.Code {
		case 401:
			return errcode.AUTH001
		case 403:
			return errcode.AUTH002
		case 404:
			return errcode.RES001
		}
	}
	return unknown(ctx)
}

func (e *Executor) loadRegistryImage(ctx context.Context, ref string, credential secretvalue.Value) error {
	if ctx.Err() != nil {
		return unknown(ctx)
	}
	if e.registryArchive == nil {
		return errcode.RUN002
	}
	archive, err := os.CreateTemp(e.stateDir, "registry-image-*")
	if err != nil {
		return unknown(ctx)
	}
	defer func() { _ = archive.Close() }()
	// Keep only an open descriptor so interruption cannot strand image data on disk.
	if err := os.Remove(archive.Name()); err != nil {
		return unknown(ctx)
	}
	if err := e.registryArchive(ctx, archive, ref, credential); err != nil {
		if ctx.Err() == nil && (errors.Is(err, errcode.REQ006) || errors.Is(err, errcode.RUN002)) {
			return errcode.RUN002
		}
		return unknown(ctx)
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil || ctx.Err() != nil {
		return unknown(ctx)
	}
	loaded, err := e.engine.ImageLoad(ctx, archive, client.ImageLoadWithQuiet(true),
		client.ImageLoadWithPlatforms(ocispec.Platform{OS: "linux", Architecture: goruntime.GOARCH}))
	if err != nil {
		return unknown(ctx)
	}
	progressErr := readImageLoadProgress(loaded)
	closeErr := loaded.Close()
	if ctx.Err() == nil && errors.Is(progressErr, errcode.RUN002) {
		return errcode.RUN002
	}
	if progressErr != nil || closeErr != nil || ctx.Err() != nil {
		return unknown(ctx)
	}
	return nil
}

// Keep a transport failure distinct from malformed JSON, even when both
// would otherwise reach the decoder as io.ErrUnexpectedEOF.
type imageLoadReader struct {
	io.Reader
	interrupted bool
}

func (r *imageLoadReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		r.interrupted = true
	}
	return n, err
}

func readImageLoadProgress(body io.Reader) error {
	source := &imageLoadReader{Reader: body}
	limit := &io.LimitedReader{R: source, N: 1 << 20}
	decoder := json.NewDecoder(limit)
	for {
		var frame struct {
			jsonstream.Message
			LegacyError string `json:"error"`
		}
		err := decoder.Decode(&frame)
		if source.interrupted {
			return errcode.WORK002
		}
		if errors.Is(err, io.EOF) && limit.N > 0 {
			return nil
		}
		if err == nil && frame.Error != nil {
			code := frame.Error.Code
			if code == 408 || code == 429 || code >= 500 && code < 600 {
				return errcode.WORK002
			}
		}
		if err != nil || frame.Error != nil || frame.LegacyError != "" {
			return errcode.RUN002
		}
	}
}

func matchesImageDigest(digests []string, ref string) bool {
	return slices.Contains(digests, ref) || (strings.HasPrefix(ref, "docker.io/") &&
		(slices.Contains(digests, strings.TrimPrefix(ref, "docker.io/")) ||
			(strings.HasPrefix(ref, "docker.io/library/") && slices.Contains(digests, strings.TrimPrefix(ref, "docker.io/library/")))))
}
