//go:build linux

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/update"
)

func TestRejectBeforeOfflineSigning(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *fixture){
		"short observation": func(_ *testing.T, f *fixture) {
			f.p.Promotion.ObservedSince = f.p.Promotion.ObservedSince.Add(time.Second)
		},
		"future publication":        func(_ *testing.T, f *fixture) { f.p.Promotion.PublishedAt = f.now.Add(time.Hour) },
		"wrong origin":              func(_ *testing.T, f *fixture) { f.p.Promotion.Source = strings.Repeat("a", 40) },
		"expired timestamp":         func(_ *testing.T, f *fixture) { f.p.TimestampExpires = f.now },
		"expired compatibility":     func(_ *testing.T, f *fixture) { f.p.Promotion.CompatibleUntil = f.now },
		"backport on fresh channel": func(_ *testing.T, f *fixture) { f.p.Promotion.Backport = true },
		"root mismatch":             func(_ *testing.T, f *fixture) { f.p.RootSHA256 = strings.Repeat("0", 64) },
		"manifest mismatch":         func(_ *testing.T, f *fixture) { f.p.Promotion.ManifestSHA256 = strings.Repeat("0", 64) },
		"wrong minimum":             func(_ *testing.T, f *fixture) { f.p.Promotion.MinSafeVersion = "v1.0.0" },
		"unreviewed nightly":        func(_ *testing.T, f *fixture) { f.p.Promotion.Channel = "nightly" },
		"missing signature": func(t *testing.T, f *fixture) {
			must(t, os.Remove(filepath.Join(f.o.bundle, "linux-amd64/codename-agent.sigstore.json")))
		},
		"modified binary": func(t *testing.T, f *fixture) {
			must(t, os.WriteFile(filepath.Join(f.o.bundle, "linux-amd64/codename-server"), []byte("replacement"), 0600))
		},
		"bad manifest signature": func(t *testing.T, f *fixture) {
			must(t, os.WriteFile(filepath.Join(f.o.bundle, "SHA256SUMS.sigstore.json"), []byte("replacement"), 0600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			change(t, f)
			f.reject(t)
		})
	}
}

func (f *fixture) reject(t *testing.T) {
	t.Helper()
	err := f.o.stage(t.Context(), f.p, f.now, fixtureVerify)
	if err == nil || errors.Is(err, errPending) || newPath(f.o.out) != nil {
		t.Fatalf("unexpected stage result %v", err)
	}
}

func TestRejectWrongDetachedSignatureAndChangedInputs(t *testing.T) {
	f := setup(t)
	if err := f.o.stage(t.Context(), f.p, f.now, fixtureVerify); !errors.Is(err, errPending) {
		t.Fatal(err)
	}
	sign(t, f.o.work, "targets", f.keys["snapshot"])
	f.reject(t)
	f.p.TargetsExpire = f.p.TargetsExpire.Add(-time.Hour)
	if err := f.o.stage(t.Context(), f.p, f.now, fixtureVerify); err == nil || !strings.Contains(err.Error(), "inputs changed") {
		t.Fatalf("unexpected stage result %v", err)
	}
}

func TestNeverReplacePreviouslyApprovedBytes(t *testing.T) {
	f := setup(t)
	f.finish(t, "targets", "snapshot", "timestamp")
	if err := f.o.stage(t.Context(), f.p, f.now, fixtureVerify); err == nil {
		t.Fatal("replaced previous repository")
	}
	f.advance(t)
	f.reject(t)
	f.p.Promotion.Channel = "stable"
	previous := f.p.PreviousTimestampSHA256
	f.p.PreviousTimestampSHA256 = strings.Repeat("a", 64)
	f.reject(t)
	f.p.PreviousTimestampSHA256 = previous
	must(t, os.WriteFile(filepath.Join(f.o.previous, "targets/beta/linux/amd64/codename-server/latest"), []byte("replaced"), 0600))
	f.reject(t)
}

func TestEarlierVersionRecalledAfterPromotion(t *testing.T) {
	f := setup(t)
	f.finish(t, "targets", "snapshot", "timestamp")
	older := f.p.Promotion.Version
	f.advance(t)
	f.p.Promotion.Version = "v0.1.0-rc.2"
	f.p.Promotion.Source = strings.Repeat("2", 40)
	f.o.bundle = filepath.Join(f.dir, "new-rc")
	f.makeBundle(t)
	f.finish(t, "targets", "snapshot", "timestamp")
	server := f.client(t, update.Server, "beta")
	download(t, server, older, update.Server+" "+older)
	next := f.p.Promotion.Version
	download(t, server, next, update.Server+" "+next)
	f.advance(t)
	f.p.Promotion = nil
	f.o.bundle = ""
	f.p.Recall = &recall{"beta", older, "replaced by a later candidate"}
	f.finish(t, "targets", "snapshot", "timestamp")
	view, err := server.Open(t.Context())
	must(t, err)
	if view.Latest().Version != next || view.Latest().Recalled {
		t.Fatal("recall replaced latest")
	}
	if _, err = view.Download(t.Context(), older, nil); !errors.Is(err, update.ErrRecalled) {
		t.Fatalf("rollback to recalled version: %v", err)
	}
	download(t, server, next, update.Server+" "+next)
}

func TestRoleSeparation(t *testing.T) {
	f := setup(t)
	key := read(t, filepath.Join(f.dir, "snapshot.pem"))
	must(t, os.WriteFile(filepath.Join(f.dir, "targets.pem"), key, 0600))
	o := options{plan: filepath.Join(f.dir, "init.json"), keys: f.dir, work: f.o.work, out: f.o.out}
	if err := o.createRoot(f.now); !errors.Is(err, update.ErrPolicy) {
		t.Fatalf("role separation: %v", err)
	}
}
