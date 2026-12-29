package bootstrap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	local "github.com/codename-dev/codename/internal/cp/local/install"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

func testOCIBinding() ociTrustedKey {
	return ociTrustedKey{ociKeyBinding{Organization: work.ID{1}, Registry: work.ID{2}, Generation: 3},
		bytes.Repeat([]byte{7}, ed25519.PublicKeySize)}
}

// Match the offline CLI's single-object array, standard base64 and newline.
func cliTrustJSON(t *testing.T, key ociTrustedKey) []byte {
	t.Helper()
	raw, err := json.Marshal([]struct {
		Organization, Registry work.ID
		Generation             work.Generation
		PublicKey              []byte
	}{{key.Organization, key.Registry, key.Generation, key.PublicKey}})
	requireKeyTest(t, err)
	return append(raw, '\n')
}

func TestOCITrustPublicBinding(t *testing.T) {
	key := testOCIBinding()
	valid := string(cliTrustJSON(t, key))
	got, err := parseOCIBinding([]byte(valid))
	if err != nil || got.ociKeyBinding != key.ociKeyBinding || !bytes.Equal(got.PublicKey, key.PublicKey) {
		t.Fatalf("failed to read CI output: %v", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key.PublicKey)
	for _, invalid := range []string{
		"null", "[]", "[null]", valid + valid, "[" + valid[1:len(valid)-2] + "," + valid[1:],
		strings.Replace(valid, key.Organization.String(), work.ID{}.String(), 1),
		strings.Replace(valid, key.Registry.String(), "bad", 1),
		strings.Replace(valid, "Organization", "organization", 1),
		strings.Replace(valid, `"Generation":3`, `"Generation":0`, 1),
		strings.Replace(valid, `"Generation":3`, `"Generation":9223372036854775808`, 1),
		strings.Replace(valid, `"Generation":3`, `"Generation":1,"Generation":3`, 1),
		strings.Replace(valid, `"PublicKey"`, `"PrivateKey":"private-canary","PublicKey"`, 1),
		strings.Replace(valid, encoded, "invalid", 1),
		strings.Replace(valid, encoded, base64.StdEncoding.EncodeToString(make([]byte, 32)), 1),
		strings.Replace(valid, encoded, base64.StdEncoding.EncodeToString(make([]byte, 64)), 1),
	} {
		if _, err := parseOCIBinding([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid binding %q", invalid)
		}
	}
}

func TestOCITrustUsage(t *testing.T) {
	var out, stderr bytes.Buffer
	start := []string{"install", "oci-trust"}
	if RunWithOutput(t.Context(), append(start, "--help"), &out, &stderr) != 0 ||
		out.String() != ociTrustUsage+"\n" || stderr.Len() != 0 {
		t.Fatal("missing offline help")
	}
	args := []string{"--installation", work.ID{1}.String(), "--trust-file", "/root/trust.json", "--sha256", strings.Repeat("a", 64)}
	for _, extra := range [][]string{
		{"--installation", work.ID{}.String()}, {"--sha256", "bad"}, {"--trust-file", "../trust.json"},
		{"--trust-file", "/etc/codename/api/secret"}, {"--ci-key-file", "private-canary"}, {"private-canary"},
	} {
		out.Reset()
		stderr.Reset()
		if RunWithOutput(t.Context(), append(append(start, args...), extra...), &out, &stderr) != 2 ||
			out.Len() != 0 || strings.Contains(stderr.String(), "private-canary") {
			t.Fatalf("accepted or exposed bad input %s", extra[0])
		}
	}
	if !localRoot() && RunWithOutput(t.Context(), append(start, args...), &out, &stderr) != 2 {
		t.Fatal("dry-run did not require root")
	}
}

// Only generated role settings and numeric test owners are needed. No user,
// unit, database, certificate or signing key is created by the fixture.
func ociHostFixture(t *testing.T) (ociTrustHost, planeState) {
	t.Helper()
	if !localRoot() {
		t.Skip("isolated root fixture for distinct role owners")
	}
	dir, state := planeFixture(t)
	files, err := state.roleFiles(dir)
	requireKeyTest(t, err)
	requireKeyTest(t, state.writeFiles(dir, files))
	state.Phase, state.ManagedBoot = "running", true
	requireKeyTest(t, state.save(dir))
	locks := t.TempDir()
	return ociTrustHost{
		dir: dir, installLock: filepath.Join(locks, "install"), upgradeLock: filepath.Join(locks, "upgrade"),
		lookupRoles:   func() (local.UIDs, error) { return maps.Clone(state.UIDs), nil },
		checkServices: func(context.Context) error { return nil },
	}, state
}

func trustRequest(t *testing.T, id work.ID, key ociTrustedKey) []string {
	t.Helper()
	raw := cliTrustJSON(t, key)
	path := filepath.Join(t.TempDir(), "trust.json")
	requireKeyTest(t, os.WriteFile(path, raw, 0o600))
	return []string{"--installation", id.String(), "--trust-file", path, "--sha256", fmt.Sprintf("%x", sha256.Sum256(raw))}
}

func runTrustRequest(t *testing.T, h ociTrustHost, args []string, code int, want string) {
	t.Helper()
	var out, stderr bytes.Buffer
	got := h.run(t.Context(), args, &out, &stderr)
	if got != code || !strings.Contains(out.String()+stderr.String(), want) ||
		strings.Contains(out.String()+stderr.String(), "private-canary") || code == 0 && stderr.Len() != 0 {
		t.Fatalf("got %d, %q, %q, want %d and %q", got, out.String(), stderr.String(), code, want)
	}
}

func TestOCITrustRegistration(t *testing.T) {
	h, s := ociHostFixture(t)
	key := testOCIBinding()
	args := trustRequest(t, s.Options.ID, key)
	base := filepath.Join(h.dir, ociTrustDir)
	runTrustRequest(t, h, args, 0, "dry-run")
	if !absent(base, h.installLock, h.upgradeLock) {
		t.Fatal("dry-run changed disk")
	}
	args = append(args, "--apply")
	runTrustRequest(t, h, args, 0, "added binding")
	requireKeyTest(t, s.verifyFiles(h.dir))
	checkOCIPair(t, h.dir, s, key)
	first := trustPairPath(t, h.dir)
	before, err := os.Lstat(filepath.Join(first, "api.json"))
	requireKeyTest(t, err)
	next := key
	next.Generation++
	next.PublicKey = bytes.Repeat([]byte{8}, ed25519.PublicKeySize)
	runTrustRequest(t, h, append(trustRequest(t, s.Options.ID, next), "--apply"), 0, "added binding")
	runTrustRequest(t, h, args, 0, "unchanged")
	after, err := os.Lstat(filepath.Join(first, "api.json"))
	if err != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
		t.Fatal("rewrote an existing binding")
	}
	next.Generation--
	runTrustRequest(t, h, append(trustRequest(t, s.Options.ID, next), "--apply"), 1, "different key")
	keys, err := s.ociTrustPair(h.dir)
	requireKeyTest(t, err)
	next.Generation++
	if len(keys) != 2 || !bytes.Equal(keys[key.ociKeyBinding], key.PublicKey) || !bytes.Equal(keys[next.ociKeyBinding], next.PublicKey) {
		t.Fatal("changed another binding")
	}
	saved, err := readPlaneForID(h.dir, s.Options.ID)
	requireKeyTest(t, err)
	requireKeyTest(t, saved.verifyFiles(h.dir))
	if !maps.Equal(saved.Files, s.Files) {
		t.Fatal("changed the installation record")
	}
}

func trustPairPath(t *testing.T, dir string) string {
	t.Helper()
	base := filepath.Join(dir, ociTrustDir)
	dirs, err := os.ReadDir(base)
	if err != nil || len(dirs) != 1 || !ociDirectory(base) {
		t.Fatal("missing root-owned trust directory")
	}
	return filepath.Join(base, dirs[0].Name())
}

func checkOCIPair(t *testing.T, dir string, state planeState, key ociTrustedKey) {
	t.Helper()
	pair := trustPairPath(t, dir)
	for _, role := range []string{"api", "worker"} {
		path := filepath.Join(pair, role+".json")
		info, err := os.Lstat(path)
		if err != nil || !validate.OwnedByUID(info, int(state.UIDs[role])) || info.Mode() != 0o400 {
			t.Fatalf("unsafe %s trust file", role)
		}
		verify, err := readOCITrustKeys(path)
		requireKeyTest(t, err)
		got, ok := verify(key.Organization, key.Registry, key.Generation)
		if !ok || !bytes.Equal(got, key.PublicKey) {
			t.Fatalf("unusable %s file", role)
		}
	}
	_, err := state.ociTrustPair(dir)
	requireKeyTest(t, err)
}

func TestOCITrustLocks(t *testing.T) {
	h, s := ociHostFixture(t)
	args := append(trustRequest(t, s.Options.ID, testOCIBinding()), "--apply")
	for _, lock := range []string{h.installLock, h.upgradeLock} {
		unlock, err := update.Lock(lock)
		requireKeyTest(t, err)
		runTrustRequest(t, h, args, 1, "lock")
		unlock()
		if !absent(filepath.Join(h.dir, ociTrustDir)) {
			t.Fatal("published while another installation change held the lock")
		}
	}
}

func TestOCITrustRoleSelection(t *testing.T) {
	h, s := ociHostFixture(t)
	key := testOCIBinding()
	t.Setenv(ociKeyFileEnv, "")
	requireKeyTest(t, os.Unsetenv(ociKeyFileEnv))
	id := s.Options.ID
	runTrustRequest(t, h, append(trustRequest(t, id, key), "--apply"), 0, "added binding")
	for _, role := range []string{"api", "worker"} {
		t.Run(role, func(t *testing.T) {
			checkRoleTrust(t, h.dir, role, s, key)
		})
	}
}

func checkRoleTrust(t *testing.T, dir, role string, s planeState, key ociTrustedKey) {
	t.Helper()
	id := s.Options.ID
	dsn := filepath.Join(dir, "db/initial", role+".dsn")
	uid := int(s.UIDs[role])
	keys, err := configuredOCIKeys(dir, role, "", id, dsn, uid)
	if err != nil || keys == nil {
		t.Fatal("managed trust was not loaded")
	}
	got, ok := keys(key.Organization, key.Registry, key.Generation)
	if !ok || !bytes.Equal(got, key.PublicKey) {
		t.Fatal("wrong managed binding")
	}
	if _, err := configuredOCIKeys(dir, role, "", work.ID{9}, dsn, uid); err == nil {
		t.Fatal("adopted another installation's binding")
	}
	if keys, err := configuredOCIKeys(dir, role, "", id, "/other.dsn", uid); err != nil || keys != nil {
		t.Fatal("enabled managed keys on a custom installation")
	}
	t.Setenv(ociKeyFileEnv, "")
	if keys, err := configuredOCIKeys(dir, role, "", id, dsn, uid); err != nil || keys != nil {
		t.Fatal("ignored empty key override")
	}
	manual := key
	manual.Registry = work.ID{7}
	explicit := filepath.Join(t.TempDir(), "custom.json")
	requireKeyTest(t, os.WriteFile(explicit, cliTrustJSON(t, manual), 0o600))
	t.Setenv(ociKeyFileEnv, explicit)
	keys, err = configuredOCIKeys(dir, role, explicit, id, dsn, uid)
	requireKeyTest(t, err)
	_, original := keys(key.Organization, key.Registry, key.Generation)
	_, override := keys(manual.Organization, manual.Registry, manual.Generation)
	if original || !override {
		t.Fatal("mixed managed keys with an explicit key file")
	}
}

func TestOCITrustCapacity(t *testing.T) {
	h, s := ociHostFixture(t)
	key := testOCIBinding()
	base := filepath.Join(h.dir, ociTrustDir)
	requireKeyTest(t, os.Mkdir(base, 0o755))
	requireKeyTest(t, os.Chmod(base, 0o755))
	for n := 1; n <= ociKeyLimit; n++ {
		key.Generation = work.Generation(n)
		raw := cliTrustJSON(t, key)
		pair := filepath.Join(base, ociBindingName(s.Options.ID, raw))
		requireKeyTest(t, os.Mkdir(pair, 0o755))
		requireKeyTest(t, os.Chmod(pair, 0o755))
		for _, role := range []string{"api", "worker"} {
			path := filepath.Join(pair, role+".json")
			requireKeyTest(t, os.WriteFile(path, raw, 0o400))
			requireKeyTest(t, os.Chown(path, int(s.UIDs[role]), -1))
		}
	}
	runTrustRequest(t, h, append(trustRequest(t, s.Options.ID, key), "--apply"), 0, "unchanged")
	key.Generation++
	runTrustRequest(t, h, append(trustRequest(t, s.Options.ID, key), "--apply"), 1, "limit")
	keys, err := s.ociTrustPair(h.dir)
	if err != nil || len(keys) != ociKeyLimit {
		t.Fatal("changed a full trust set")
	}
}

func TestOCITrustPublicationInterrupted(t *testing.T) {
	h, s := ociHostFixture(t)
	entry := testOCIBinding()
	interrupted := func(path string, uid int, raw []byte, limit int64) error {
		if uid == int(s.UIDs["worker"]) {
			return io.ErrShortWrite
		}
		return publishSecretKeyFile(path, uid, raw, limit)
	}
	for prior := range 2 {
		err := s.publishOCIBinding(t.Context(), h.dir, entry, interrupted)
		if !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("lost failure: %v", err)
		}
		keys, err := s.ociTrustPair(h.dir)
		if err != nil || len(keys) != prior {
			t.Fatal("published half a binding")
		}
		args := append(trustRequest(t, s.Options.ID, entry), "--apply")
		runTrustRequest(t, h, args, 0, "added binding")
		entry.Generation++
	}
}

func TestOCITrustInputBoundaries(t *testing.T) {
	raw := cliTrustJSON(t, testOCIBinding())
	digest := sha256.Sum256(raw)
	source := filepath.Join(t.TempDir(), "trust.json")
	requireKeyTest(t, os.WriteFile(source, raw, 0o600))
	_, err := readOCIBindingInput(source, digest)
	requireKeyTest(t, err)
	bad := func(path string, want [sha256.Size]byte) {
		t.Helper()
		if _, err := readOCIBindingInput(path, want); err == nil || strings.Contains(err.Error(), "private-canary") {
			t.Fatalf("accepted or exposed untrusted input %s", filepath.Base(path))
		}
	}
	bad(source, [sha256.Size]byte{})
	link := filepath.Join(t.TempDir(), "link")
	requireKeyTest(t, os.Symlink(source, link))
	bad(link, digest)
	parent := filepath.Join(t.TempDir(), "linked-parent")
	requireKeyTest(t, os.Symlink(filepath.Dir(source), parent))
	bad(filepath.Join(parent, "trust.json"), digest)
	requireKeyTest(t, os.Chmod(source, 0o644))
	bad(source, digest)
	requireKeyTest(t, os.Chmod(source, 0o600))
	requireKeyTest(t, os.Link(source, filepath.Join(t.TempDir(), "alias")))
	bad(source, digest)
	for _, data := range [][]byte{[]byte("-----BEGIN PRIVATE KEY-----\nprivate-canary"), bytes.Repeat([]byte(" "), ociTrustLimit+1)} {
		path := filepath.Join(t.TempDir(), "input")
		requireKeyTest(t, os.WriteFile(path, data, 0o600))
		bad(path, sha256.Sum256(data))
	}
}

func TestOCITrustPreservesOperatorSettings(t *testing.T) {
	for _, name := range []string{"api/environment", "worker/environment", "peers.env", "worker/server.json"} {
		t.Run(name, func(t *testing.T) {
			h, s := ociHostFixture(t)
			path := filepath.Join(h.dir, name)
			raw, err := os.ReadFile(path)
			requireKeyTest(t, err)
			if name == "worker/server.json" {
				raw = bytes.Replace(raw, []byte("supply/intake.sock"), []byte("supply/other.sock"), 1)
			} else {
				raw = append(raw, []byte(ociKeyFileEnv+"=/work/private-canary\n")...)
			}
			requireKeyTest(t, os.WriteFile(path, raw, s.Files[name].Mode))
			// Even matching recorded hashes cannot opt a custom configuration
			// into an installer-managed trust directory.
			file := s.Files[name]
			file.SHA256 = sha256.Sum256(raw)
			s.Files[name] = file
			requireKeyTest(t, s.save(h.dir))
			runTrustRequest(t, h, append(trustRequest(t, s.Options.ID, testOCIBinding()), "--apply"), 1, name)
			requireKeyTest(t, s.verifyFiles(h.dir))
			if !absent(filepath.Join(h.dir, ociTrustDir)) {
				t.Fatal("customized installation gained trust keys")
			}
		})
	}
}

func TestOCITrustInstallationChecks(t *testing.T) {
	h, s := ociHostFixture(t)
	args := append(trustRequest(t, s.Options.ID, testOCIBinding()), "--apply")
	runTrustRequest(t, h, append(trustRequest(t, work.ID{9}, testOCIBinding()), "--apply"), 1, "UUID")
	changed := h
	changed.lookupRoles = func() (local.UIDs, error) {
		uids := maps.Clone(s.UIDs)
		uids["worker"]++
		return uids, nil
	}
	runTrustRequest(t, changed, args, 1, "UID")
	changed = h
	changed.checkServices = func(context.Context) error { return errors.New("unexpected systemd override") }
	runTrustRequest(t, changed, args, 1, "override")
	changed = h
	changed.dir = filepath.Join(t.TempDir(), "linked-config")
	requireKeyTest(t, os.Symlink(h.dir, changed.dir))
	runTrustRequest(t, changed, args, 1, "directory")
	s.Phase = "stopped"
	requireKeyTest(t, s.save(h.dir))
	runTrustRequest(t, h, args, 1, "completed")
	s.Phase, s.ManagedBoot = "running", false
	requireKeyTest(t, s.save(h.dir))
	runTrustRequest(t, h, args, 1, "installer-managed")
	if !absent(filepath.Join(h.dir, ociTrustDir)) {
		t.Fatal("installation checks ran after publication")
	}
}

func TestOCITrustRejectsDamagedPair(t *testing.T) {
	for _, fault := range []string{"partial", "content", "owner", "mode", "hardlink", "symlink", "pair link", "directory link", "writable", "extra"} {
		t.Run(fault, func(t *testing.T) {
			h, s := ociHostFixture(t)
			key := testOCIBinding()
			args := append(trustRequest(t, s.Options.ID, key), "--apply")
			runTrustRequest(t, h, args, 0, "added binding")
			pair := trustPairPath(t, h.dir)
			path := filepath.Join(pair, "worker.json")
			switch fault {
			case "partial":
				requireKeyTest(t, os.Remove(path))
			case "content":
				key.PublicKey[0]++
				requireKeyTest(t, os.WriteFile(path, cliTrustJSON(t, key), 0o400))
			case "owner":
				requireKeyTest(t, os.Chown(path, int(s.UIDs["api"]), -1))
			case "mode":
				requireKeyTest(t, os.Chmod(path, 0o644))
			case "hardlink":
				requireKeyTest(t, os.Link(path, filepath.Join(h.dir, "copy")))
			case "symlink", "pair link", "directory link":
				switch fault {
				case "pair link":
					path = pair
				case "directory link":
					path = filepath.Dir(pair)
				}
				other := filepath.Join(h.dir, "original")
				requireKeyTest(t, os.Rename(path, other))
				requireKeyTest(t, os.Symlink(other, path))
			case "writable":
				requireKeyTest(t, os.Chmod(pair, 0o777))
			case "extra":
				requireKeyTest(t, os.WriteFile(filepath.Join(pair, "private-canary"), []byte("private-canary"), 0o400))
			}
			runTrustRequest(t, h, args, 1, "inconsistent")
			if _, err := s.ociTrustPair(h.dir); err == nil {
				t.Fatal("silently repaired or ignored damage")
			}
		})
	}
}
