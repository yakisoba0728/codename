//go:build linux

package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/platform/update"
)

func (f *fixture) nextRC(t *testing.T, version string) {
	t.Helper()
	f.advance(t)
	f.p.Promotion.Version = version
	f.p.Promotion.Backport = false
	f.o.bundle = filepath.Join(f.dir, version)
	f.makeBundle(t)
}

func TestPinnedLineBackportAndRecall(t *testing.T) {
	f := setup(t)
	f.finish(t, "targets", "snapshot", "timestamp")
	first := f.p.Promotion.Version
	f.minorPin = "v0.1"
	pinned := f.client(t, update.Agent, "beta")
	download(t, pinned, first, update.Agent+" "+first)
	f.minorPin = ""
	current := f.client(t, update.Agent, "beta")
	const next = "v0.2.0-rc.1"
	f.nextRC(t, next)
	f.finish(t, "targets", "snapshot", "timestamp")
	download(t, current, next, update.Agent+" "+next)
	download(t, pinned, first, update.Agent+" "+first)
	view, err := pinned.Open(t.Context())
	must(t, err)
	if _, err := view.Download(t.Context(), next, nil); !errors.Is(err, update.ErrPolicy) {
		t.Fatalf("cross-minor version selected: %v", err)
	}

	const patch = "v0.1.1-rc.1"
	f.nextRC(t, patch)
	f.reject(t) // An older line needs an explicit backport decision.
	f.p.Promotion.Backport = true
	f.p.Promotion.MinSafeVersion = patch
	f.finish(t, "targets", "snapshot", "timestamp")
	download(t, current, next, update.Agent+" "+next)
	download(t, pinned, patch, update.Agent+" "+patch)
	view, err = pinned.Open(t.Context())
	must(t, err)
	if view.Latest().Version != patch {
		t.Fatal("pinned line missed its patch")
	}
	if _, err = view.Download(t.Context(), first, nil); !errors.Is(err, update.ErrPolicy) {
		t.Fatalf("minor safety floor bypassed: %v", err)
	}
	unpinned, err := current.Open(t.Context())
	must(t, err)
	if _, err = unpinned.Download(t.Context(), first, nil); !errors.Is(err, update.ErrPolicy) {
		t.Fatalf("unpinned rollback bypassed minor safety floor: %v", err)
	}

	f.advance(t)
	f.o.bundle, f.p.Promotion = "", nil
	f.p.Recall = &recall{"beta", patch, "recalled backport"}
	f.finish(t, "targets", "snapshot", "timestamp")
	view, err = pinned.Open(t.Context())
	must(t, err)
	if !errors.Is(view.Latest().Recall(), update.ErrRecalled) {
		t.Fatal("pinned alias still active")
	}
	download(t, current, next, update.Agent+" "+next)
}

func TestOnlyPublishedPrecedingMinorAcceptsBackports(t *testing.T) {
	f := setup(t)
	f.finish(t, "targets", "snapshot", "timestamp")
	for _, version := range []string{"v0.2.0-rc.1", "v1.0.0-rc.1"} {
		f.nextRC(t, version)
		f.finish(t, "targets", "snapshot", "timestamp")
	}
	f.nextRC(t, "v0.1.1-rc.1")
	f.p.Promotion.Backport = true
	f.reject(t)
}

func TestInvalidOrAbsentMinorNeverFallsBackToLatest(t *testing.T) {
	f := setup(t)
	f.finish(t, "targets", "snapshot", "timestamp")
	for _, pin := range []string{"v0.1.0", "v0", "0.1", "v00.1", "v0.9", "latest"} {
		f.minorPin = pin
		repo := f.client(t, update.Server, "beta")
		if _, err := repo.Open(t.Context()); !errors.Is(err, update.ErrPolicy) {
			t.Fatalf("unexpected result for %q: %v", pin, err)
		}
	}
}
