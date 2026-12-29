package docker

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/moby/moby/client"
)

// ObserveTemplateEngine uses the installed node's Unix socket and the same
// version check as CheckEngine. Neither an image nor a container is needed.
func ObserveTemplateEngine(ctx context.Context, path string) (work.TemplateEngine, error) {
	engine, err := unixClient(path)
	if err != nil {
		return work.TemplateEngine{}, work.ErrTemplateTarget
	}
	defer func() { _ = engine.Close() }()
	return observeTemplateEngine(ctx, engine)
}

func observeTemplateEngine(ctx context.Context, engine *client.Client) (work.TemplateEngine, error) {
	caps, err := engineCapabilities(ctx, engine)
	if err != nil || len(caps.Diagnostics) != 0 {
		return work.TemplateEngine{}, work.ErrTemplateTarget
	}
	snapshot, err := engine.Info(ctx, client.InfoOptions{})
	info := snapshot.Info
	if err != nil || info.OSType != "linux" || info.NCPU < 1 || info.MemTotal < 1 {
		return work.TemplateEngine{}, work.ErrTemplateTarget
	}
	arch := info.Architecture
	switch arch {
	case "x86_64", "amd64":
		arch = "amd64"
	case "aarch64", "arm64":
		arch = "arm64"
	default:
		return work.TemplateEngine{}, work.ErrTemplateTarget
	}
	return work.TemplateEngine{OS: info.OSType, Architecture: arch, CPUs: info.NCPU, MemoryBytes: info.MemTotal}, nil
}
