package install

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	if !ownsAddress(out, addr, "12345") || ownsAddress(out, addr, "1234") || ownsAddress(out, "127.0.0.2:0", "12345") ||
		ownsAddress(strings.Replace(out, "LISTEN", "ESTAB", 1), addr, "12345") || managedListener(t.Context(), "invalid", "12345") {
		t.Fatal("expected an exact address and main process ID match")
	}
}

func TestUnixSocketRequiresListeningRoleProcess(t *testing.T) {
	const path = "/run/codename/transition/review.sock"
	const out = `u_str LISTEN 0 4096 /run/codename/transition/review.sock 128 * 0 users:(("codename-server",pid=12345,fd=9))
u_str LISTEN 0 4096 /run/codename/sign/work.sock 129 * 0 users:(("codename-server",pid=1234,fd=5))`
	if !ownsSocket(out, path, "12345") || ownsSocket(out, path, "1234") ||
		ownsSocket(out, path+".old", "12345") || ownsSocket(strings.ReplaceAll(out, "LISTEN", "ESTAB"), path, "12345") {
		t.Fatal("expected an exact listening socket and main process ID match")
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

	if err := requireSystemFiles(etc); err != nil {
		t.Fatal(err)
	}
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

func TestSystemdDropInInterruptedPublication(t *testing.T) {
	etc := installationEtc(t)
	files := systemFiles()
	target := "systemd/system/" + unit("worker") + ".d/sockets.conf"
	for path, source := range files {
		if path != target {
			if err := publishSystemFile(etc, path, source); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(etc, target)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".codename-123"), []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkUnits(etc); err != nil {
		t.Fatalf("interruption before link blocked resume: %v", err)
	}
	if err := requireSystemFiles(etc); err == nil || !strings.Contains(err.Error(), target) {
		t.Fatal("accepted missing drop-in for a completed installation")
	}
	if err := publishSystemFile(etc, target, files[target]); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(dir, ".codename-456")); err != nil {
		t.Fatal(err)
	}
	if err := checkUnits(etc); err != nil {
		t.Fatalf("interruption after link blocked resume: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".codename-789.conf"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if checkUnits(etc) == nil {
		t.Fatal("accepted a conflicting drop-in")
	}
}

func TestSystemdLoadedUnitMatchesPackage(t *testing.T) {
	const loaded = `User=codename-signer
Group=codename-signer
LoadState=loaded
FragmentPath=/etc/systemd/system/codename-server@.service
DropInPaths=/etc/systemd/system/codename-server@signer.service.d/sockets.conf
NeedDaemonReload=no
`
	if !matchesUnit("signer", loaded) || matchesUnit("worker", loaded) {
		t.Fatal("incorrect role match")
	}
	for before, after := range map[string]string{
		"LoadState=loaded":      "LoadState=masked",
		"NeedDaemonReload=no":   "NeedDaemonReload=yes",
		"Group=codename-signer": "Group=root",
		"User=codename-signer":  "User=codename-api",
		"FragmentPath=/etc":     "FragmentPath=/run",
		"@.service":             "@signer.service",
		"DropInPaths=":          "DropInPaths=/run/systemd/system/service.d/other.conf ",
		"sockets.conf":          "other.conf",
	} {
		if matchesUnit("signer", strings.Replace(loaded, before, after, 1)) {
			t.Errorf("accepted %q", after)
		}
	}
}

func TestSystemdSignerSocketAccess(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		data, err := roles.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	accounts := strings.Join(strings.Fields(read("codename.conf")), " ")
	directories := strings.Join(strings.Fields(read("codename-tmpfiles.conf")), " ")
	var writable []string
	for line := range strings.Lines(read(unit("signer") + ".d/sockets.conf")) {
		if paths, ok := strings.CutPrefix(line, "ReadWritePaths="); ok {
			writable = append(writable, strings.Fields(paths)...)
		}
	}
	for name, peer := range map[string]string{"sign": "worker", "transition": "api"} {
		dir := "/run/codename/" + name
		if !strings.Contains(accounts, "g codename-"+name+" -") ||
			!strings.Contains(accounts+" ", "m codename-"+peer+" codename-"+name+" ") ||
			!strings.Contains(directories, "d "+dir+" 2750 codename-signer codename-"+name+" -") ||
			!slices.Contains(writable, dir) {
			t.Fatalf("missing signer write access or %s group access to %s", peer, dir)
		}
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

func TestSystemdPlanRefusesLinkedOverrideAndBootDirectories(t *testing.T) {
	for _, name := range []string{unit("") + ".d", unit("signer") + ".d", "multi-user.target.wants"} {
		t.Run(name, func(t *testing.T) {
			etc := installationEtc(t)
			base := filepath.Join(etc, "systemd/system")
			if err := os.MkdirAll(base, 0o755); err != nil {
				t.Fatal(err)
			}
			other := installationEtc(t)
			if err := os.Symlink(other, filepath.Join(base, name)); err != nil {
				t.Fatal(err)
			}
			if err := checkUnits(etc); err == nil {
				t.Fatal("accepted a redirected service directory")
			}
			if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
				t.Fatal("plan changed the linked directory")
			}
		})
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
		want, sourceErr := roles.ReadFile(source)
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
