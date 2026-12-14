package bootstrap

import (
	"bytes"
	"strings"
	"testing"
)

func TestLocalCommandsAreListedAndStillRoutedByBootstrap(t *testing.T) {
	dir := t.TempDir()
	exec := func(args ...string) (int, string) {
		var stdout bytes.Buffer
		options := Options{ConfigDir: dir, Stdout: &stdout, Stderr: &bytes.Buffer{}, Getenv: func(string) string { return "" }}
		return run(t.Context(), args, options, credentialStore{}), stdout.String()
	}

	_, listing := exec("__complete", "")
	for _, name := range []string{"doctor", "support-bundle", "mcp", "version", "completion"} {
		if !strings.Contains(listing, name+"\t") {
			t.Errorf("completion does not list %q: %q", name, listing)
		}
	}
	if _, listing = exec("__complete", "mcp", ""); !strings.Contains(listing, "serve\t") {
		t.Errorf("mcp completion does not list serve: %q", listing)
	}
	if strings.Contains(listing, "help\t") {
		t.Errorf("completion lists the hidden help command: %q", listing)
	}

	if exit, out := exec("mcp", "serve", "--help"); exit != 0 || !strings.Contains(out, "usage: codename mcp serve") {
		t.Errorf("mcp serve was not routed to bootstrap: exit %d output %q", exit, out)
	}
	if _, out := exec("doctor", "-o", "json"); !strings.Contains(out, `"checks"`) {
		t.Errorf("doctor was not routed to diagnostics: %q", out)
	}
	if exit, out := exec("support-bundle", "--config-root", dir); exit == 2 || !strings.Contains(out, `"checks"`) {
		t.Errorf("support-bundle was not routed to diagnostics: exit %d output %q", exit, out)
	}
}
