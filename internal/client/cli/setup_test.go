//go:build unix

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	setupPassword = "fixture password with spaces"
	setupCode     = "027316"
	setupURI      = "otpauth://totp/Codename:owner?secret=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	setupSecret   = "cdn_st_fixture-setup-token"
)

type setupFixture struct {
	t                        *testing.T
	host                     setupHost
	progress                 setupProgress
	calls, begins, completes int
	input                    []string
	env                      string
	reject                   bool
}

// The fake implements the existing init --first-admin file contract. It
// never opens the installation's real config, socket, keyring or accounts.
func newSetupFixture(t *testing.T) *setupFixture {
	t.Helper()
	dir := t.TempDir()
	f := &setupFixture{t: t, progress: setupProgress{Phase: "Pending", Next: "begin"}}
	f.host = setupHost{token: filepath.Join(dir, "setup-token"), kit: filepath.Join(dir, "recovery-master.age"), runDir: dir, invoke: f.invoke}
	if err := os.WriteFile(f.host.kit, []byte("fixture-master-key"), 0o400); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *setupFixture) private(path string) string {
	f.t.Helper()
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0o600 {
		f.t.Fatal("missing or non-private secret file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	defer clear(data)
	return strings.TrimSuffix(string(data), "\n")
}

func (f *setupFixture) invoke(_ context.Context, args ...string) ([]byte, error) {
	f.t.Helper()
	f.calls++
	f.safe(strings.Join(args, " "))
	switch {
	case slices.Equal(args, []string{"--status"}):
	case len(args) == 4 && slices.Equal(args[:3], []string{"--account", "owner", "--password-file"}):
		if f.progress.Next == "begin" {
			if f.private(args[3]) != setupPassword {
				f.t.Fatal("incorrect password")
			}
			f.begins++
			until := time.Now().UTC().Add(5 * time.Minute)
			f.progress = setupProgress{Phase: "Pending", Next: "verify", PendingFile: f.host.token + ".pending", ExpiresAt: &until}
			pending, _ := json.Marshal(map[string]any{"account": "owner", "totpURI": setupURI, "setupToken": setupSecret, "expiresAt": until})
			if err := os.WriteFile(f.progress.PendingFile, pending, 0o600); err != nil {
				f.t.Fatal(err)
			}
		}
	case len(args) == 3 && slices.Equal(args[:2], []string{"--resume", "--totp-file"}):
		if f.progress.Next == "done" {
			return json.Marshal(f.progress)
		}
		if f.progress.Next != "verify" || f.private(args[2]) != setupCode {
			f.t.Fatal("unexpected verification")
		}
		if f.reject {
			return []byte(setupSecret), errors.New(setupSecret)
		}
		f.completes++
		if err := os.Remove(f.progress.PendingFile); err != nil {
			f.t.Fatal(err)
		}
		f.progress = setupProgress{Phase: "Ready", Next: "done", RecoveryCodesFile: f.host.token + ".recovery-codes"}
	default:
		f.t.Fatal("unexpected server arguments")
	}
	return json.Marshal(f.progress)
}

func (f *setupFixture) safe(text string) {
	f.t.Helper()
	for _, secret := range []string{setupSecret, setupPassword, setupCode, "otpauth:", "AAAAAAAAAAAAAAAA", "fixture-master-key", "cdn_recovery_"} {
		if strings.Contains(text, secret) {
			f.t.Fatal("secret reached argv, a prompt or output")
		}
	}
}

func (f *setupFixture) prompt(ctx context.Context, prompt string) ([]byte, error) {
	f.t.Helper()
	f.safe(prompt)
	if len(f.input) == 0 {
		f.t.Fatal("unexpected prompt")
	}
	if strings.Contains(prompt, ".codename-setup-") {
		if expires, ok := ctx.Deadline(); !ok || !expires.Equal(*f.progress.ExpiresAt) {
			f.t.Fatal("authenticator input did not inherit expiry")
		}
		files, _ := filepath.Glob(filepath.Join(f.host.runDir, ".codename-setup-*"))
		if len(files) != 1 || !strings.Contains(prompt, files[0]) || f.private(files[0]) != setupURI {
			f.t.Fatal("expected only the private authenticator URI during the TOTP prompt")
		}
	}
	answer := f.input[0]
	f.input = f.input[1:]
	if answer == "" {
		return nil, errors.New(setupSecret)
	}
	return []byte(answer), nil
}

func (f *setupFixture) run(want int, args ...string) string {
	f.t.Helper()
	var out, diagnostic bytes.Buffer
	args = append([]string{"setup", "-o", "json"}, args...)
	root, s := newCommand(f.t.Context(), args, Options{Stdout: &out, Stderr: &diagnostic, CanPrompt: true, ReadSecret: f.prompt,
		Stdin: unreadableInput{f.t}, Getenv: func(key string) string {
			if key == "CODENAME_NONINTERACTIVE" {
				return f.env
			}
			if key == "CODENAME_TOKEN" {
				f.t.Fatal("local setup requested a management credential")
			}
			return ""
		}})
	command, _, _ := root.Find([]string{"setup"})
	root.RemoveCommand(command)
	root.AddCommand(s.setupCommand(f.t.Context(), func() (setupHost, error) { return f.host, nil }))
	root.SetArgs(args)
	got := 0
	if err := root.ExecuteContext(f.t.Context()); err != nil {
		got = s.report(err)
	}
	f.safe(out.String() + diagnostic.String())
	if got != want || !json.Valid(out.Bytes()) || strings.Count(out.String(), "\n") != 1 {
		f.t.Fatalf("exit %d, want %d, output %q, diagnostic %q", got, want, out.String(), diagnostic.String())
	}
	if files, _ := filepath.Glob(filepath.Join(f.host.runDir, ".codename-setup-*")); len(files) != 0 {
		f.t.Fatal("interactive secret left behind")
	}
	return out.String()
}

func TestSetupInteractiveAndCompletedRetry(t *testing.T) {
	f := newSetupFixture(t)
	f.input = []string{setupPassword, setupPassword, setupCode}
	if !strings.Contains(f.run(0, "--status"), `"next":"begin"`) || len(f.input) != 3 {
		t.Fatal("status changed registration")
	}
	first := f.run(0, "--account", "owner")
	for _, item := range []string{`"next":"done"`, f.host.kit, f.progress.RecoveryCodesFile} {
		if !strings.Contains(first, item) {
			t.Errorf("missing %s", item)
		}
	}
	if f.run(0, "--account", "owner") != first || f.run(0, "--resume", "--totp-file", "/no-longer-present") != first ||
		f.begins != 1 || f.completes != 1 || len(f.input) != 0 {
		t.Fatal("completed registration prompted or ran again")
	}
	if err := os.Remove(f.host.kit); err != nil {
		t.Fatal(err)
	}
	f.progress.RecoveryCodesFile = ""
	if strings.Contains(f.run(0, "--status"), "recovery") {
		t.Fatal("claimed to have missing recovery files")
	}
}

func TestSetupInterruptedOrDenied(t *testing.T) {
	f := newSetupFixture(t)
	f.input = []string{setupPassword, "password mismatch"}
	f.run(2, "--account", "owner")
	if f.begins != 0 {
		t.Fatal("mismatched password reached begin")
	}
	f.input = []string{setupPassword, setupPassword, ""}
	f.run(3, "--account", "owner")
	if !strings.Contains(f.run(0, "--status"), `"next":"verify"`) {
		t.Fatal("interruption lost the pending state")
	}
	f.run(9, "--account", "someone-else")
	f.reject = true
	f.input = []string{setupCode}
	f.run(3, "--resume")
	f.reject = false
	f.input = []string{setupCode}
	f.run(0, "--account", "owner")
	if f.begins != 1 || f.completes != 1 {
		t.Fatal("retry did not continue the pending registration")
	}
}

func TestSetupFileInputAndRepeatedSteps(t *testing.T) {
	f := newSetupFixture(t)
	f.env = "1"
	password, code, uri := f.host.token+".password", f.host.token+".code", f.host.token+".uri"
	if err := os.WriteFile(password, []byte(setupPassword+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(code, []byte(setupCode+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	start := []string{"--account", "owner", "--password-file", password}
	export := append(slices.Clone(start), "--totp-uri-file", uri)
	f.run(2, "--account", "owner")
	f.run(2, append(slices.Clone(start), "--totp-uri-file", code)...)
	if f.begins != 0 || f.private(code) != setupCode {
		t.Fatal("existing output changed or allowed a begin")
	}
	first := f.run(0, export...)
	if !strings.Contains(first, `"next":"verify"`) || !strings.Contains(first, uri) || f.private(uri) != setupURI {
		t.Fatal("provisioning file must contain only the URI")
	}
	if err := os.Remove(password); err != nil {
		t.Fatal(err)
	}
	f.run(0, start...)
	f.run(2, export...)
	f.run(2, "--resume")
	f.run(0, "--resume", "--non-interactive", "--totp-file", code)
	if err := os.Remove(code); err != nil {
		t.Fatal(err)
	}
	f.run(0, "--resume", "--totp-file", code)
	f.run(0, export...)
	if f.begins != 1 || f.completes != 1 {
		t.Fatal("file input replayed")
	}
}

func TestSetupRejectsInvalidModesBeforeServer(t *testing.T) {
	f := newSetupFixture(t)
	for _, args := range [][]string{
		{}, {"--status", "--account", "owner"}, {"--resume", "--password-file", "/tmp/secret"},
		{"--account", "owner", "--totp-file", "/tmp/code"}, {"--account", "owner", "--password-file", ""},
		{"--account", "owner", "--password-file", "relative"}, {"--account", "owner", "--totp-uri-file", "/tmp/uri"},
		{"--account", "two words"}, {"--account", "owner", "--server", "https://other.test"},
		{"--status", setupSecret}, {"--password=" + setupPassword}, {"--status", "--totp-file", "/tmp/code"},
	} {
		f.run(2, args...)
	}
	if f.calls != 0 {
		t.Fatal("invalid arguments reached local server")
	}
}

func TestSetupRefusesUnknownProgressAndUnsafePending(t *testing.T) {
	f := newSetupFixture(t)
	f.progress.Next = "renew"
	f.run(0, "--status")
	f.run(3, "--account", "owner")
	f.progress.Next = "begin"
	f.input = []string{setupPassword, setupPassword, ""}
	f.run(3, "--account", "owner")
	if err := os.Chmod(f.progress.PendingFile, 0o644); err != nil {
		t.Fatal(err)
	}
	f.run(9, "--resume")
	if err := os.Remove(f.progress.PendingFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.host.kit, f.progress.PendingFile); err != nil {
		t.Fatal(err)
	}
	f.run(9, "--resume")
	f.progress.PendingFile = setupSecret
	f.run(9, "--status")
	f.host.invoke = func(context.Context, ...string) ([]byte, error) {
		return fmt.Appendf(nil, `{"phase":"Ready","next":"done","error":%q}`, setupSecret), nil
	}
	f.run(9, "--status")
}

func TestSetupOccupiedRecoveryPathAndLostReply(t *testing.T) {
	f := newSetupFixture(t)
	codes := f.host.token + ".recovery-codes"
	if err := os.WriteFile(codes, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.run(9, "--account", "owner")
	if f.begins != 0 || f.private(codes) != "keep" {
		t.Fatal("consumed token or changed recovery codes")
	}
	if err := os.Remove(codes); err != nil {
		t.Fatal(err)
	}
	f.host.invoke = func(ctx context.Context, args ...string) ([]byte, error) {
		result, err := f.invoke(ctx, args...)
		if args[0] == "--resume" {
			f.progress.RecoveryCodesFile = ""
			return nil, errors.New(setupSecret)
		}
		return result, err
	}
	f.input = []string{setupPassword, setupPassword, setupCode}
	f.run(9, "--account", "owner")
	for _, args := range [][]string{{"--status"}, {"--resume"}, {"--account", "owner"}} {
		result := f.run(0, args...)
		if !strings.Contains(result, `"next":"done"`) || strings.Contains(result, "recoveryCodesFile") {
			t.Fatal("misreported a lost completion response")
		}
	}
	if f.completes != 1 || f.begins != 1 {
		t.Fatal("lost response triggered a second mutation")
	}
}

func TestSetupExpiredPromptDiscardsCodeAndURI(t *testing.T) {
	f := newSetupFixture(t)
	f.input = []string{setupPassword, setupPassword, ""}
	f.run(3, "--account", "owner")
	expired := time.Now().UTC().Add(-time.Minute)
	f.progress.ExpiresAt = &expired
	data, _ := json.Marshal(map[string]any{"account": "owner", "totpURI": setupURI, "expiresAt": expired})
	if err := os.WriteFile(f.progress.PendingFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.input = []string{setupCode}
	f.run(3, "--resume")
	if f.completes != 0 {
		t.Fatal("submitted an expired code")
	}
}
