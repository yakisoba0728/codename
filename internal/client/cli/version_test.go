package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

func fakeBuild(version, commit, modified string) func() (*debug.BuildInfo, bool) {
	return func() (*debug.BuildInfo, bool) {
		settings := []debug.BuildSetting{{Key: "vcs.revision", Value: commit}, {Key: "vcs.modified", Value: modified}}
		return &debug.BuildInfo{GoVersion: "go1.27.5", Main: debug.Module{Version: version}, Settings: settings}, true
	}
}

func run(t *testing.T, options Options, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	options.Stdout, options.Stderr = &stdout, &stderr
	if options.Getenv == nil {
		options.Getenv = func(string) string { return "" }
	}
	exit := Run(context.Background(), args, options)
	return exit, stdout.String(), stderr.String()
}

func TestVersionText(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options Options
		want    string
	}{
		{"build info", Options{ReadBuildInfo: fakeBuild("v1.2.3", "0123456789abcdef0123", "false")}, "codename v1.2.3 (0123456789ab, go1.27.5, "},
		{"dirty", Options{ReadBuildInfo: fakeBuild("v1.2.3", "0123456789abcdef0123", "true")}, "(0123456789ab-dirty, "},
		{"linker version wins", Options{Version: "2.0.0", ReadBuildInfo: fakeBuild("(devel)", "abc", "false")}, "codename 2.0.0 (abc, "},
		{"devel fallback", Options{Version: "dev", ReadBuildInfo: fakeBuild("(devel)", "", "")}, "codename devel (unknown, go1.27.5, "},
	} {
		exit, out, _ := run(t, tc.options, "version")
		if exit != 0 || !strings.Contains(out, tc.want) || !strings.HasSuffix(out, ")\n") {
			t.Errorf("%s: exit %d output %q", tc.name, exit, out)
		}
	}
}

func TestVersionJSON(t *testing.T) {
	exit, out, _ := run(t, Options{ReadBuildInfo: fakeBuild("v1.2.3", "abc", "false")}, "version", "-o", "json")
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil || exit != 0 {
		t.Fatalf("exit %d output %q: %v", exit, out, err)
	}
	if len(got) != 4 || got["version"] != "v1.2.3" || got["revision"] != "abc" || got["goVersion"] != "go1.27.5" || !strings.Contains(got["platform"], "/") {
		t.Errorf("version document %v", got)
	}
}

func TestVersionRejectsBadInput(t *testing.T) {
	for _, args := range [][]string{{"version", "extra"}, {"version", "-o", "xml"}, {"version", "-o", "ndjson"}} {
		if exit, out, _ := run(t, Options{}, args...); exit != 2 || out != "" {
			t.Errorf("%v: exit %d output %q", args, exit, out)
		}
	}
}

func TestCompletionScripts(t *testing.T) {
	_, bash, _ := run(t, Options{}, "completion", "bash")
	if !strings.HasPrefix(bash, "# bash completion V2 for codename") || !strings.Contains(bash, "__complete") {
		t.Errorf("bash script header or entrypoint missing: %.80q", bash)
	}
	for _, shell := range []string{"zsh", "fish", "powershell"} {
		if exit, out, _ := run(t, Options{}, "completion", shell); exit != 0 || !strings.Contains(out, "codename") {
			t.Errorf("%s: exit %d output length %d", shell, exit, len(out))
		}
	}
	for _, args := range [][]string{{"completion", "tcsh"}, {"completion"}, {"completion", "bash", "zsh"}} {
		if exit, out, _ := run(t, Options{}, args...); exit != 2 || out != "" {
			t.Errorf("%v: exit %d output %q", args, exit, out)
		}
	}
}

func TestCompletionIsStaticAndLocal(t *testing.T) {
	var touched int
	options := Options{
		NewClient: func(context.Context, Connection) (client.ClientInterface, error) {
			touched++
			return nil, errors.New("unexpected API client")
		},
		LoadCredential: func(context.Context, string) (secretvalue.Value, error) {
			touched++
			return secretvalue.Value{}, errors.New("unexpected credential read")
		},
		Contexts: failingContexts{touched: &touched},
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"__complete", "app", ""}, ":"},
		{[]string{"__complete", ""}, "operation"},
		{[]string{"__complete", "comp"}, "completion"},
		{[]string{"__complete", "--output", ""}, "ndjson"},
		{[]string{"__complete", "--lang", ""}, "ko"},
		{[]string{"__complete", "completion", ""}, "powershell"},
	} {
		if exit, out, _ := run(t, options, tc.args...); exit != 0 || !strings.Contains(out, tc.want) {
			t.Errorf("%v: exit %d output %q", tc.args, exit, out)
		}
	}
	if touched != 0 {
		t.Errorf("completion touched the API, credentials or contexts %d times", touched)
	}
}

type failingContexts struct{ touched *int }

func (c failingContexts) Active(context.Context) (string, error) {
	*c.touched++
	return "", errors.New("read")
}
func (c failingContexts) Load(context.Context, string) (SavedContext, error) {
	*c.touched++
	return SavedContext{}, errors.New("read")
}
func (c failingContexts) List(context.Context) ([]SavedContext, error) {
	*c.touched++
	return nil, errors.New("read")
}
func (c failingContexts) Use(context.Context, string) error { *c.touched++; return errors.New("write") }
