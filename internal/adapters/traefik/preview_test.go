package traefik

import (
	"bytes"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func TestPreviewRoutesAreExclusiveAndLoopbackOnly(t *testing.T) {
	f := newFixture(t)
	listener := netip.MustParseAddrPort("127.0.0.1:12200")
	zone := "preview.example.test"
	host := "pr-17-web-preview." + zone
	if !errors.Is(f.renderer.PublishPreviews(listener, []string{host}), ErrRoute) {
		t.Fatal("implicitly enabled")
	}
	if err := f.renderer.Close(); err != nil {
		t.Fatal(err)
	}
	opts := Options{EntryPoint: "secure", PreviewZone: zone}
	renderer, err := New(t.Context(), f.directory, f.probe, opts)
	if err != nil {
		t.Fatal(err)
	}
	f.renderer = renderer
	for _, h := range []string{zone, host, "unrelated." + zone} {
		intent := fixtureIntent(1, "10.20.5.3")
		intent.Hostname = runtime.ApprovedHostname(h)
		if len(renderer.Validate(intent, runtime.CapabilitySet{Runtime: work.RuntimeDocker})) == 0 {
			t.Fatal("ordinary route may enter reserved zone")
		}
	}
	for _, invalid := range [][]string{{host, host}, {"other." + zone}, {"pr-17-web-preview.example.test"}, {"pr-17-web.preview." + zone}, {"*." + zone}} {
		if !errors.Is(renderer.PublishPreviews(listener, invalid), ErrRoute) {
			t.Fatal("published invalid preview")
		}
	}
	if !errors.Is(renderer.PublishPreviews(netip.MustParseAddrPort("10.1.2.3:88"), []string{host}), ErrRoute) {
		t.Fatal("external proxy")
	}
	if err = renderer.PublishPreviews(listener, []string{host}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.directory, previewPath)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(got, []byte("Host(\x60"+host+"\x60)")) || !bytes.Contains(got, []byte("http://"+listener.String())) || !bytes.Contains(got, []byte("\"tls\":{}")) || bytes.Contains(got, []byte("certResolver")) {
		t.Fatalf("unexpected preview manifest: %v", err)
	}
	if err := renderer.Close(); err != nil {
		t.Fatal(err)
	}
	f.open(t)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("stale preview survived restart")
	}
}
