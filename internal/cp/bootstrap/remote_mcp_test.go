//go:build linux

package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoteMCPConfigFile(t *testing.T) {
	const name = "CODENAME_REMOTE_MCP_FILE"
	t.Setenv(name, "")
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
	if configuredRemoteMCP() != nil {
		t.Fatal("MCP enabled by default")
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(config, []byte("initial"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(config, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "relative.json", link, dir, filepath.Join(dir, "missing")} {
		t.Setenv(name, path)
		source := configuredRemoteMCP()
		if source == nil {
			t.Fatal("explicit invalid configuration disabled silently")
		}
		if _, err := source(); err == nil {
			t.Fatal("accepted invalid configuration file")
		}
	}
	t.Setenv(name, config)
	source := configuredRemoteMCP()
	if data, err := source(); err != nil || string(data) != "initial" {
		t.Fatalf("configuration was not read: %v", err)
	}
	next := filepath.Join(dir, "next")
	if err := os.WriteFile(next, []byte("revoked"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, config); err != nil {
		t.Fatal(err)
	}
	if data, err := source(); err != nil || string(data) != "revoked" {
		t.Fatalf("did not pick up replacement: %v", err)
	}
	if err := os.Chmod(config, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := source(); err == nil {
		t.Fatal("read unprotected configuration")
	}
}
