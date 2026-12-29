package bootstrap

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

func previewRuntimeFixture(t *testing.T) RuntimeConfig {
	t.Helper()
	dir := t.TempDir()
	return RuntimeConfig{Role: work.RoleEdge, Installation: work.ID{3}, JournalPath: filepath.Join(dir, "journal.sqlite"),
		Target: work.TargetRef{Kind: work.RuntimeDocker, TargetID: work.ID{1}, AgentID: work.ID{2}},
		Edge: &EdgeRuntimeConfig{Directory: edgeDirectory(t), EntryPoint: "websecure", Listener: "127.0.0.1:8443", TraefikAPI: "127.0.0.1:8080",
			Peers:   []netip.AddrPort{netip.MustParseAddrPort("10.0.0.9:27100")},
			Preview: &EdgePreviewConfig{PublishHTTPS: true, Group: work.ID{4}, Zone: "preview.example.test", Listener: netip.MustParseAddrPort("127.0.0.1:17000"), PublicKey: strings.Repeat("01", 32), StateFile: filepath.Join(dir, previewaccess.StateFilename)}}}
}

func TestPreviewRequiresExplicitEdgeConfig(t *testing.T) {
	for name, mutate := range map[string]func(*RuntimeConfig){
		"no journal":      func(c *RuntimeConfig) { c.JournalPath = "" },
		"no consent":      func(c *RuntimeConfig) { c.Edge.Preview.PublishHTTPS = false },
		"no peers":        func(c *RuntimeConfig) { c.Edge.Peers = nil },
		"empty pin":       func(c *RuntimeConfig) { c.Edge.Preview.PublicKey = strings.Repeat("00", 32) },
		"public listener": func(c *RuntimeConfig) { c.Edge.Preview.Listener = netip.MustParseAddrPort("0.0.0.0:17000") },
		"port taken":      func(c *RuntimeConfig) { c.Edge.Preview.Listener = netip.MustParseAddrPort("127.0.0.1:8080") },
		"wrong state":     func(c *RuntimeConfig) { c.Edge.Preview.StateFile = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			config := previewRuntimeFixture(t)
			mutate(&config)
			if runtime, err := config.openEdge(t.Context()); err == nil {
				_ = runtime.Close()
				t.Fatal("accepted unsafe edge registration")
			}
		})
	}
	cfg := previewRuntimeFixture(t)
	runtime, err := cfg.openEdge(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = runtime.Close() }()
	if runtime.preview == nil || runtime.preview.config.Scope.Group != cfg.Edge.Preview.Group {
		t.Fatal("preview runtime not bound")
	}
	never := func(context.Context) error { t.Error("invalid configuration started a gateway session"); return nil }
	for _, key := range []string{"", cfg.Edge.Preview.PublicKey} {
		if err := runtime.servePreview(t.Context(), work.ID{5}, 1, 1, key, never); !errors.Is(err, errcode.AGENT001) {
			t.Fatal("expected independent signing key")
		}
	}
}
