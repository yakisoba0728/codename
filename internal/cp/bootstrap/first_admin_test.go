//go:build linux

package bootstrap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/cp/rest"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestFirstAdminCommandSelection(t *testing.T) {
	base := []string{"init", "--first-admin", "--api-uid", "123", "--socket", "/run/api.sock"}
	for _, args := range [][]string{
		{"--account", "owner", "--password", "private-value"},
		{"--account", "owner", "--password-file", "relative"},
		{"--resume", "--account", "owner"},
		{"--status", "--resume"},
		{"--status", "--password-file", "/private"},
		{"--resume", "--totp-file", setupTokenPath + ".pending"},
		{"--resume", "--totp", "private-value"},
		{"--account", "invalid name"},
		{"--account", "owner", "--totp-file", "/private"},
	} {
		var out, stderr bytes.Buffer
		exit := RunWithOutput(t.Context(), append(slices.Clone(base), args...), &out, &stderr)
		if exit != 2 || out.Len() != 0 || stderr.String() != firstAdminUsage+"\n" {
			t.Fatal("invalid options must print only the usage")
		}
	}
	var stderr bytes.Buffer
	if RunWithOutput(t.Context(), []string{"init", "--first-admin", "--help"}, io.Discard, &stderr) != 0 ||
		!strings.Contains(stderr.String(), "--resume") {
		t.Fatal("missing first administrator help")
	}
}

func TestFirstAdminTerminalInterruption(t *testing.T) {
	for _, input := range []string{"012\x03", "012345\r"} {
		var output bytes.Buffer
		tty := struct {
			io.Reader
			io.Writer
		}{strings.NewReader(input), &output}
		value, err := readAdminTerminal(t.Context(), tty, "인증 번호")
		if strings.Contains(output.String(), "012") || !strings.Contains(output.String(), "인증 번호") {
			t.Fatal("expected only the prompt on the terminal")
		}
		if strings.HasSuffix(input, "\x03") {
			if err == nil || len(value) != 0 {
				t.Fatal("Ctrl+C must discard partial input")
			}
		} else if err != nil || string(value) != "012345" {
			t.Fatal("expected the new code")
		}
	}
}

type adminFixture struct {
	firstAdmin
	t      *testing.T
	token  string
	writes []rest.LocalSetupRequest
	ready  bool
	reply  string
}

func newAdminFixture(t *testing.T) *adminFixture {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &adminFixture{t: t, token: "cdn_st_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))}
	f.runAs = f.request
	if err := f.parse([]string{"--api-uid", "123", "--socket", "/run/test.sock", "--setup-token-file", filepath.Join(dir, "token"),
		"--account", "owner", "--password-file", filepath.Join(dir, "password")}); err != nil {
		t.Fatal(err)
	}
	f.write(f.tokenFile, f.token)
	f.write(f.passwordFile, "  password with spaces  \r\n")
	return f
}

func (f *adminFixture) write(path, value string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *adminFixture) request(_ context.Context, uid int, args []string, input []byte) ([]byte, error) {
	if uid != 123 {
		f.t.Fatal("unexpected helper UID")
	}
	if slices.Equal(args, []string{"status", "--socket", f.socket}) && len(input) == 0 {
		if f.ready {
			return []byte(`{"phase":"Ready"}`), nil
		}
		return []byte(`{"phase":"Pending"}`), nil
	}
	if !slices.Equal(args, []string{"init", firstAdminHelper, f.socket}) {
		f.t.Fatal("only the socket path may accompany the helper command")
	}
	var req rest.LocalSetupRequest
	if json.Unmarshal(input, &req) != nil || req.Token != f.token {
		f.t.Fatal("unexpected private request")
	}
	f.writes = append(f.writes, req)
	if f.reply == "lost" {
		f.ready = true
		return nil, io.ErrUnexpectedEOF
	}
	if f.reply != "" {
		return []byte(f.reply), nil
	}
	challenge := rest.LocalChallenge{ChallengeId: [16]byte{1}, ExpiresAt: time.Now().Add(5 * time.Minute),
		TotpURI: "otpauth://totp/Codename:owner?issuer=Codename&secret=" + strings.Repeat("A", 32)}
	return json.Marshal(rest.LocalSetupReply{Challenge: &challenge})
}

func (f *adminFixture) start() adminProgress {
	f.t.Helper()
	status, err := f.run(f.t.Context())
	if err != nil || status.Next != "verify" || status.Phase != "Pending" || status.ExpiresAt == nil {
		f.t.Fatalf("begin failed: %v", err)
	}
	return status
}

func (f *adminFixture) resume() firstAdmin {
	cfg := f.firstAdmin
	cfg.account, cfg.passwordFile, cfg.resume, cfg.totpFile = "", "", true, cfg.tokenFile+".code"
	f.write(cfg.totpFile, "012345\n")
	return cfg
}

func TestFirstAdminRetryKeepsPendingChallenge(t *testing.T) {
	f := newAdminFixture(t)
	status := f.start()
	if _, err := os.Stat(f.tokenFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("raw setup token remained after begin")
	}
	data, err := os.ReadFile(status.PendingFile)
	if err != nil || bytes.Contains(data, []byte("password with spaces")) {
		t.Fatal("unexpected pending file")
	}
	f.write(f.tokenFile, f.token) // crash after publishing the challenge
	f.start()
	if len(f.writes) != 1 || f.writes[0].Password != "  password with spaces  " {
		t.Fatal("repeated begin or changed password")
	}
	cfg := f.resume()
	f.reply = `{"Code":"E-AUTH-003"}`
	_, err = cfg.run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "--resume") || len(f.writes) != 2 {
		t.Fatal("expected a retryable TOTP failure")
	}
	if req := f.writes[1]; req.ChallengeID != (work.ID{1}) || req.TOTP != "012345" || req.Password != "" {
		t.Fatal("resume failed to reuse the original challenge")
	}
	after, err := os.ReadFile(status.PendingFile)
	if err != nil || !bytes.Equal(data, after) {
		t.Fatal("retry changed pending state")
	}
	f.write(f.tokenFile+".recovery-codes", "already saved")
	if _, err := cfg.run(t.Context()); err == nil || len(f.writes) != 2 {
		t.Fatal("sent complete without a new destination for recovery codes")
	}
}

func TestFirstAdminLostCompleteResponse(t *testing.T) {
	f := newAdminFixture(t)
	status := f.start()
	cfg := f.resume()
	f.reply = "lost"
	if _, err := cfg.run(t.Context()); err == nil || !strings.Contains(err.Error(), "등록은 완료") {
		t.Fatal("did not reconcile a lost completion response")
	}
	result, err := cfg.run(t.Context())
	if err != nil || result.Next != "done" || result.RecoveryCodesFile != "" || len(f.writes) != 2 {
		t.Fatal("replayed completion or advertised missing codes")
	}
	if _, err := os.Stat(status.PendingFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pending secrets remained after completion")
	}
}

func TestFirstAdminExpiredAndReissued(t *testing.T) {
	f := newAdminFixture(t)
	status := f.start()
	data, err := os.ReadFile(status.PendingFile)
	if err != nil {
		t.Fatal(err)
	}
	var expired adminPending
	if json.Unmarshal(data, &expired) != nil {
		t.Fatal("invalid pending record")
	}
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	data, err = json.Marshal(expired)
	if err != nil {
		t.Fatal(err)
	}
	f.write(status.PendingFile, string(data))
	cfg := f.resume()
	if _, err := cfg.run(t.Context()); !errors.Is(err, errRenewSetup) || len(f.writes) != 1 {
		t.Fatal("expired challenge should require local reissue")
	}
	if _, err := os.Stat(status.PendingFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired pending record still present")
	}
	f.write(f.tokenFile, f.token)
	f.start()
	f.token = "cdn_st_" + base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	f.write(f.tokenFile, f.token)
	f.start()
	if len(f.writes) != 3 || f.writes[2].Token != f.token {
		t.Fatal("renewed token did not supersede pending state")
	}
}

func TestFirstAdminReadOnlyAndInputValidation(t *testing.T) {
	f := newAdminFixture(t)
	f.write(f.passwordFile, "too short")
	if _, err := f.run(t.Context()); err == nil || len(f.writes) != 0 {
		t.Fatal("invalid input consumed the setup token")
	}
	cfg := f.firstAdmin
	cfg.account, cfg.passwordFile, cfg.status = "", "", true
	if result, err := cfg.run(t.Context()); err != nil || result.Next != "begin" || len(f.writes) != 0 {
		t.Fatal("status should report pending without starting a challenge")
	}
	f.write(f.passwordFile, "correct-length")
	f.reply = `{"Code":"E-AUTH-001"}`
	if _, err := f.run(t.Context()); !errors.Is(err, errRenewSetup) {
		t.Fatal("expected setup token renewal guidance")
	}
	if result, err := cfg.run(t.Context()); err != nil || result.Next != "renew" || len(f.writes) != 1 {
		t.Fatal("invalid token should not be used again")
	}
}
