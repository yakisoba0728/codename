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
		{"--account", "owner", "--password-file", ""},
		{"--resume", "--totp-file="},
		{"--status", "--account="},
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

func (f *adminFixture) statusCommand() firstAdmin {
	cfg := f.firstAdmin
	cfg.account, cfg.passwordFile, cfg.status = "", "", true
	return cfg
}

func (f *adminFixture) replyWithCodes() string {
	f.t.Helper()
	codes := make([]string, 10)
	for i := range codes {
		codes[i] = "cdn_recovery_" + strings.Repeat("A", 16+i)
	}
	data, err := json.Marshal(codes)
	if err != nil {
		f.t.Fatal(err)
	}
	f.reply = `{"Result":{"subjectRef":"00000000-0000-4000-8000-000000000001","recoveryCodes":` + string(data) + `}}`
	return strings.Join(codes, "\n") + "\n"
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
	if err := os.Remove(cfg.totpFile); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.run(t.Context()); err == nil || !strings.Contains(err.Error(), "복구 코드") || len(f.writes) != 2 {
		t.Fatal("must check the recovery destination before asking for a new code")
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

func TestFirstAdminConfirmedCompletionWithFailedSave(t *testing.T) {
	f := newAdminFixture(t)
	pending := f.start()
	cfg := f.resume()
	f.replyWithCodes()
	cfg.runAs = func(ctx context.Context, uid int, args []string, input []byte) ([]byte, error) {
		if len(f.writes) == 2 {
			t.Fatal("a validated completion response does not require a second status request")
		}
		data, err := f.request(ctx, uid, args, input)
		if len(input) != 0 {
			if err := os.Mkdir(f.tokenFile+".recovery-codes", 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return data, err
	}
	if _, err := cfg.run(t.Context()); err == nil || !strings.Contains(err.Error(), "등록은 완료") || !strings.Contains(err.Error(), "복구 코드") {
		t.Fatal("a local save failure must preserve the confirmed registration outcome")
	}
	if _, err := os.Stat(pending.PendingFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("confirmed completion left a pending file")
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
	if result, err := f.statusCommand().run(t.Context()); err != nil || result.Next != "renew" || result.PendingFile != "" || result.ExpiresAt != nil {
		t.Fatal("status advertised an expired challenge")
	}
	if after, err := os.ReadFile(status.PendingFile); err != nil || !bytes.Equal(data, after) {
		t.Fatal("status changed the expired pending record")
	}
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
	cfg := f.statusCommand()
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

func TestFirstAdminBeginWithoutUsableChallenge(t *testing.T) {
	for _, failure := range []string{"expired", "publish", "no response"} {
		t.Run(failure, func(t *testing.T) {
			checkUnusableChallenge(t, failure)
		})
	}
}

func checkUnusableChallenge(t *testing.T, failure string) {
	t.Helper()
	f := newAdminFixture(t)
	cfg := f.firstAdmin
	cfg.runAs = func(ctx context.Context, uid int, args []string, input []byte) ([]byte, error) {
		data, err := f.request(ctx, uid, args, input)
		if len(input) == 0 {
			return data, err
		}
		return interruptChallenge(t, f, failure, data, err)
	}
	_, err := cfg.run(t.Context())
	if err == nil || len(f.writes) != 1 {
		t.Fatal("expected one failed begin")
	}
	if failure == "no response" {
		if data, readErr := os.ReadFile(f.tokenFile); readErr != nil || string(data) != f.token || !strings.Contains(err.Error(), "--status") {
			t.Fatal("an ambiguous begin must preserve the token and suggest status")
		}
		return
	}
	if !errors.Is(err, errRenewSetup) {
		t.Fatal("expected guidance to issue a new token")
	}
	if failure == "publish" {
		if err := os.Remove(f.tokenFile + ".pending"); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := f.statusCommand().run(t.Context()); err != nil || result.Next != "renew" {
		t.Fatal("status offered a consumed token or expired challenge")
	}
}

func interruptChallenge(t *testing.T, f *adminFixture, failure string, data []byte, err error) ([]byte, error) {
	t.Helper()
	switch failure {
	case "expired":
		var reply rest.LocalSetupReply
		if err := json.Unmarshal(data, &reply); err != nil || reply.Challenge == nil {
			t.Fatal("invalid fixture challenge")
		}
		reply.Challenge.ExpiresAt = time.Now().Add(-time.Minute)
		return json.Marshal(reply)
	case "publish":
		// Block the rename after the API accepted begin.
		if err := os.Mkdir(f.tokenFile+".pending", 0o700); err != nil {
			t.Fatal(err)
		}
	case "no response":
		return nil, io.ErrUnexpectedEOF
	}
	return data, err
}

func TestFirstAdminReadyAfterInterruption(t *testing.T) {
	f := newAdminFixture(t)
	pending := f.start()
	status := f.statusCommand()
	f.ready = true
	result, err := status.run(t.Context())
	if err != nil || result.Phase != "Ready" || result.Next != "done" || result.RecoveryCodesFile != "" {
		t.Fatal("status did not distinguish server completion from missing local codes")
	}
	var out, stderr bytes.Buffer
	if result.write(&out, &stderr) != 0 || out.String() != "{\"phase\":\"Ready\",\"next\":\"done\"}\n" ||
		!strings.Contains(stderr.String(), "--resume") || !strings.Contains(stderr.String(), "다시 발급되지 않습니다") {
		t.Fatal("expected cleanup and recovery guidance only on stderr")
	}
	if _, err := os.Stat(pending.PendingFile); err != nil {
		t.Fatal("status removed the pending record")
	}
	cfg := status
	cfg.status, cfg.resume = false, true
	if result, err := cfg.run(t.Context()); err != nil || result.Next != "done" || len(f.writes) != 1 {
		t.Fatal("resuming after completion must only clean up")
	}
	if _, err := os.Stat(pending.PendingFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("resume left the pending record")
	}
	f.write(pending.PendingFile, "damaged")
	if _, err := cfg.run(t.Context()); err == nil || !strings.Contains(err.Error(), "등록은 완료") {
		t.Fatal("cleanup failure must acknowledge server completion")
	}
	if data, err := os.ReadFile(pending.PendingFile); err != nil || string(data) != "damaged" {
		t.Fatal("cleanup changed an unrecognized file")
	}
}

func TestFirstAdminRecoveryCodeStatus(t *testing.T) {
	f := newAdminFixture(t)
	progress := f.start()
	var out, stderr bytes.Buffer
	if progress.write(&out, &stderr) != 0 || !strings.Contains(stderr.String(), "--totp-file") ||
		strings.Contains(out.String()+stderr.String(), f.token) || strings.Contains(out.String()+stderr.String(), "otpauth:") {
		t.Fatal("expected noninteractive verification guidance without registration secrets")
	}
	saved := f.replyWithCodes()
	result, err := f.resume().run(t.Context())
	path := f.tokenFile + ".recovery-codes"
	if err != nil || result.Next != "done" || result.RecoveryCodesFile != path {
		t.Fatal("successful completion did not advertise the saved file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != saved {
		t.Fatal("recovery codes did not round trip")
	}
	out.Reset()
	stderr.Reset()
	if result.write(&out, &stderr) != 0 || !json.Valid(out.Bytes()) || strings.Contains(out.String()+stderr.String(), "cdn_recovery_") {
		t.Fatal("completion output must not contain recovery codes")
	}
	f.ready = true
	status := f.statusCommand()
	for _, content := range []string{saved, "truncated", strings.TrimSuffix(saved, "\n"), saved + "extra\n", strings.Repeat("short\n", 10)} {
		f.write(path, content)
		result, err := status.run(t.Context())
		if err != nil || result.Next != "done" || (result.RecoveryCodesFile != "") != (content == saved) || len(f.writes) != 2 {
			t.Fatal("ready status must only advertise a complete recovery code file")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != content {
			t.Fatal("status modified the recovery code file")
		}
	}
	reader, writer := io.Pipe()
	_ = reader.Close()
	defer func() { _ = writer.Close() }()
	stderr.Reset()
	if result.write(writer, &stderr) != 1 || !strings.Contains(stderr.String(), "--status") {
		t.Fatal("failed output must direct the caller to check status")
	}
}
