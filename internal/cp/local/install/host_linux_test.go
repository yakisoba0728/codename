package install

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/deploy/roles"
)

func TestInstallationResources(t *testing.T) {
	if !supportedOS("ID=ubuntu\nVERSION_ID=\"24.04\"\n") || supportedOS("ID=debian\nVERSION_ID=24.04") || supportedOS("ID=ubuntu\nVERSION_ID=22.04") {
		t.Fatal("unsupported release detection")
	}
	if checkMemory("MemTotal: 1000000 kB", "evaluation") != nil || checkMemory("MemTotal: 1000000 kB", "standard") == nil ||
		checkMemory("MemTotal: 2000000 kB", "standard") != nil || checkMemory("MemTotal: abc kB", "evaluation") == nil {
		t.Fatal("memory boundary")
	}
	if checkSpace("Avail IFree\n67108864 512") != nil {
		t.Fatal("exactly enough space")
	}
	for _, out := range []string{"Avail IFree\n67108863 512", "Avail IFree\n67108864 511", "Avail IFree\n- -", ""} {
		if checkSpace(out) == nil {
			t.Errorf("accepted %q", out)
		}
	}
}

func TestInstallationPortAndListenerOwner(t *testing.T) {
	occupied, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := occupied.Addr().String()
	if checkPort(t.Context(), addr) == nil {
		t.Error("accepted occupied listener")
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	if err := checkPort(t.Context(), addr); err != nil {
		t.Fatal(err)
	}
	out := "LISTEN 0 4096 " + addr + " 0.0.0.0:* users:((\"codename-server\",pid=12345,fd=7))"
	if !ownsAddress(out, addr, "12345") || ownsAddress(out, addr, "1234") || ownsAddress(out, "127.0.0.2:0", "12345") {
		t.Fatal("expected an exact address and main process ID match")
	}
}

func TestSystemdFilesPublishOnceAndPreserveChanges(t *testing.T) {
	etc := installationEtc(t)
	if err := checkUnits(etc); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(etc); err != nil || len(entries) != 0 {
		t.Fatal("preflight wrote to the configuration tree")
	}
	files := systemFiles()
	if len(files) != 7 {
		t.Fatal("missing role drop-ins")
	}
	root, err := os.OpenRoot(etc)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	checkPublishedFiles(t, root, files)

	if err := checkUnits(etc); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(etc, tmpFile)
	if err := os.WriteFile(path, []byte("operator settings"), 0o644); err != nil {
		t.Fatal(err)
	}
	if checkUnits(etc) == nil || publishSystemFile(etc, tmpFile, files[tmpFile]) == nil {
		t.Fatal("accepted conflicting settings")
	}
	if body, err := root.ReadFile(tmpFile); err != nil || string(body) != "operator settings" {
		t.Fatal("changed operator settings")
	}
}

func TestSystemdFilesRefuseExistingInstanceAndLinkedParents(t *testing.T) {
	etc := installationEtc(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(etc, "sysusers.d")); err != nil {
		t.Fatal(err)
	}
	if checkUnits(etc) == nil {
		t.Fatal("accepted linked parent")
	}
	etc = installationEtc(t)
	parent := filepath.Join(etc, "systemd/system")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, unit("worker")), []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	if checkUnits(etc) == nil {
		t.Fatal("accepted unmanaged instance")
	}
}

func installationEtc(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func checkPublishedFiles(t *testing.T, root *os.Root, files map[string]string) {
	t.Helper()
	etc := root.Name()
	for target, source := range files {
		if err := publishSystemFile(etc, target, source); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(etc, target)
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0o644 {
			t.Fatalf("metadata for %s: %v", target, err)
		}
		got, err := root.ReadFile(target)
		want, sourceErr := roles.Files.ReadFile(source)
		if err != nil || sourceErr != nil || !bytes.Equal(got, want) {
			t.Fatalf("wrong packaged file for %s", target)
		}
		if err := publishSystemFile(etc, target, source); err != nil {
			t.Fatal(err)
		}
		again, err := os.Lstat(path)
		if err != nil || !os.SameFile(info, again) {
			t.Fatal("replaced a matching file")
		}
	}
}
