//go:build linux

package update

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// privateDir keeps fixtures independent of the caller's umask. Release files
// must live in directories that only their owner can change.
func privateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadFileRejectsUnsafeFiles(t *testing.T) {
	dir := privateDir(t)
	name := filepath.Join(dir, "config.json")
	if err := WriteFile(name, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if raw, err := ReadFile(name, 2); err != nil || string(raw) != "{}" {
		t.Fatalf("safe file: %q %v", raw, err)
	}
	if raw, err := ReadFile(name, math.MaxInt64); err != nil || string(raw) != "{}" {
		t.Fatalf("maximum limit: %q %v", raw, err)
	}
	if _, err := ReadFile(name, 1); !errors.Is(err, ErrPolicy) {
		t.Fatalf("oversized file: %v", err)
	}
	if _, err := ReadFile(filepath.Join(dir, "missing.json"), 2); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(name, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(link, 2); !errors.Is(err, ErrPolicy) {
		t.Fatalf("symbolic link: %v", err)
	}
	if _, err := ReadFile(dir+"/./config.json", 2); !errors.Is(err, ErrPolicy) {
		t.Fatalf("unclean path: %v", err)
	}
	hard := filepath.Join(dir, "hard.json")
	if err := os.Link(name, hard); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(name, 2); !errors.Is(err, ErrPolicy) {
		t.Fatalf("second hard link: %v", err)
	}
	if err := os.Remove(hard); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseFileRejectsWritableFileAndDirectory(t *testing.T) {
	dir := privateDir(t)
	name := filepath.Join(dir, "config.json")
	if err := WriteFile(name, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []os.FileMode{0o664, 0o646} {
		if err := os.Chmod(name, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadFile(name, 2); !errors.Is(err, ErrPolicy) {
			t.Fatalf("writable by others %v: %v", mode, err)
		}
	}
	if err := os.Chmod(name, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(name, 2); !errors.Is(err, ErrPolicy) {
		t.Fatalf("group-writable directory: %v", err)
	}
	if err := WriteFile(name, []byte("{}"), 0o600); !errors.Is(err, ErrPolicy) {
		t.Fatalf("write into a group-writable directory: %v", err)
	}
}

func TestUpdateMutationsPreserveUnmanagedEntries(t *testing.T) {
	dir := privateDir(t)
	original, hard, link, folder := filepath.Join(dir, "original"), filepath.Join(dir, "hard"), filepath.Join(dir, "link"), filepath.Join(dir, "dir")
	if err := WriteFile(original, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, hard); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{hard, link, folder} {
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteFile(name, []byte("changed"), 0o600); !errors.Is(err, ErrPolicy) {
			t.Fatalf("unexpected replacement of %s: %v", name, err)
		}
		if err := RemoveFile(name); !errors.Is(err, ErrPolicy) {
			t.Fatalf("unexpected removal of %s: %v", name, err)
		}
		if current, err := os.Lstat(name); err != nil || !os.SameFile(info, current) {
			t.Fatalf("changed an unmanaged entry %s", name)
		}
	}
	if err := os.Remove(hard); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := RemoveFile(original); err != nil {
			t.Fatalf("repeat removal: %v", err)
		}
	}
}

func TestLockRequiresPrivateTrustedDirectory(t *testing.T) {
	dir := privateDir(t)
	state := filepath.Join(dir, "state")
	unlock, err := Lock(state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(state); err == nil {
		t.Fatal("second holder acquired the state lock")
	}
	unlock()
	if err := os.Chmod(state, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(state); !errors.Is(err, ErrPolicy) {
		t.Fatalf("state directory readable by the group: %v", err)
	}
	if _, err := Lock("relative/state"); !errors.Is(err, ErrPolicy) {
		t.Fatalf("relative state directory: %v", err)
	}
}

func TestLockRefusesRedirectedStateAndUnmanagedLock(t *testing.T) {
	dir := privateDir(t)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(link, "state"), dir + "/./state", dir + "/bad\nname"} {
		if _, err := Lock(path); !errors.Is(err, ErrPolicy) {
			t.Fatalf("unexpected lock under %q: %v", path, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "state")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused lock created a state directory: %v", err)
	}
	original := filepath.Join(dir, "original")
	if err := WriteFile(original, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, filepath.Join(dir, "lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); !errors.Is(err, ErrPolicy) {
		t.Fatalf("accepted a lock with another name: %v", err)
	}
}
