package bootstrap

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/cp/rest"
	"golang.org/x/term"
)

type adminFiles struct {
	dir   *os.Root
	lock  *os.File
	token string
}

func (files adminFiles) remove(name string) error {
	if files.dir.Remove(name) != nil || files.lock.Sync() != nil {
		return errAdminFile
	}
	return nil
}

func validAdminToken(value string) bool {
	encoded, ok := strings.CutPrefix(value, "cdn_st_")
	if !ok || len(encoded) != 43 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	defer clear(raw)
	return err == nil && len(raw) == 32
}

func validAdminChallenge(challenge rest.LocalChallenge) bool {
	return challenge.ChallengeId != [16]byte{} && !challenge.ExpiresAt.IsZero() && adminSecret(challenge.TotpURI) != ""
}

func adminSecret(value string) string {
	uri, err := url.Parse(value)
	if err != nil || uri.Scheme != "otpauth" || uri.Host != "totp" {
		return ""
	}
	key := uri.Query().Get("secret")
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(key)
	defer clear(raw)
	if err != nil || len(raw) != 20 {
		return ""
	}
	return key
}

func (cfg firstAdmin) pending(files adminFiles) (*adminPending, error) {
	data, err := readSetupFile(files.dir, files.token+".pending", 16<<10)
	defer clear(data)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var pending adminPending
	if err != nil || json.Unmarshal(data, &pending) != nil || pending.Socket != cfg.socket || pending.APIUID != cfg.apiUID ||
		!validAdminAccount(pending.Account) || !validAdminToken(pending.Token) || !validAdminChallenge(pending.LocalChallenge) {
		return nil, errAdminFile
	}
	return &pending, nil
}

func (cfg firstAdmin) load(files adminFiles) (string, *adminPending, error) {
	data, err := readSetupFile(files.dir, files.token, 128)
	defer clear(data)
	if !errors.Is(err, os.ErrNotExist) && (err != nil || !validAdminToken(string(data))) {
		return "", nil, errAdminFile
	}
	token := string(data)
	pending, err := cfg.pending(files)
	if err != nil || pending == nil {
		return token, nil, err
	}

	// A crash can leave both records after begin. A different raw token,
	// however, is a deliberate reissue by init --resume.
	if token == pending.Token {
		if !cfg.status && files.remove(files.token) != nil {
			return "", nil, errAdminFile
		}
		token = ""
	}
	if token != "" || !pending.ExpiresAt.After(time.Now()) {
		if !cfg.status && files.remove(files.token+".pending") != nil {
			return "", nil, errAdminFile
		}
		return token, nil, nil
	}
	return "", pending, nil
}

func (files adminFiles) checkRecoveryDestination() error {
	_, err := files.dir.Lstat(files.token + ".recovery-codes")
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return errAdminFile
	default:
		return errors.New("기존 복구 코드 파일은 덮어쓰지 않습니다. 다른 안전한 위치로 옮기고 init --first-admin --resume으로 이어가세요")
	}
}

const (
	adminRecoveryCount = 10
	adminRecoveryMax   = 128
)

func validAdminRecoveryCode(code []byte) bool {
	return len(code) >= 16 && len(code) <= adminRecoveryMax && !bytes.ContainsAny(code, "\r\n")
}

// Check the same line format written by complete. This cannot establish
// whether the server still accepts any particular code.
func (files adminFiles) hasRecoveryCodes() bool {
	data, err := readSetupFile(files.dir, files.token+".recovery-codes", adminRecoveryCount*(adminRecoveryMax+1))
	defer clear(data)
	if err != nil {
		return false
	}
	for range adminRecoveryCount {
		line, rest, ok := bytes.Cut(data, []byte("\n"))
		if !ok || !validAdminRecoveryCode(line) {
			return false
		}
		data = rest
	}
	return len(data) == 0
}

func (cfg firstAdmin) done(files adminFiles) (adminProgress, error) {
	status := adminProgress{Phase: "Ready", Next: "done"}
	if files.hasRecoveryCodes() {
		status.RecoveryCodesFile = cfg.tokenFile + ".recovery-codes"
	}
	if cfg.status {
		_, err := files.dir.Lstat(files.token + ".pending")
		status.cleanupPending = !errors.Is(err, os.ErrNotExist)
		return status, nil
	}
	pending, err := cfg.pending(files)
	if err != nil {
		return status, errors.New("첫 관리자 등록은 완료됐지만 임시 등록 파일을 확인하지 못했습니다. 파일 권한과 --api-uid, --socket을 확인하세요")
	}
	if pending != nil && files.remove(files.token+".pending") != nil {
		return status, errors.New("첫 관리자 등록은 완료됐지만 임시 등록 파일을 지우지 못했습니다. 파일 권한을 확인하고 다시 실행하세요")
	}
	return status, nil
}

func adminPassword(ctx context.Context, path string) ([]byte, error) {
	value, err := readAdminInput(ctx, path, "첫 관리자 비밀번호", 1024)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(value) || utf8.RuneCount(value) < 12 || len(value) > 1024 {
		clear(value)
		return nil, errors.New("비밀번호는 12자 이상, UTF-8 기준 1,024바이트 이하여야 합니다")
	}
	if path == "" {
		again, err := readAdminInput(ctx, "", "비밀번호 확인", 1024)
		defer clear(again)
		if err != nil {
			clear(value)
			return nil, err
		}
		if !bytes.Equal(value, again) {
			clear(value)
			return nil, errors.New("비밀번호를 두 번 똑같이 입력하세요")
		}
	}
	return value, nil
}

func adminTOTP(ctx context.Context, path string, pending *adminPending) ([]byte, error) {
	prompt := ""
	if path == "" {
		prompt = fmt.Sprintf("인증 앱에서 %s 계정에 시간 기반 키 %s 를 등록하세요. 이미 등록했다면 새 번호를 사용하세요.\r\n인증 번호 6자리 (만료 %s)",
			pending.Account, adminSecret(pending.TotpURI), pending.ExpiresAt.Local().Format(time.RFC3339))
	}
	value, err := readAdminInput(ctx, path, prompt, 6)
	if err != nil {
		return nil, err
	}
	if len(value) != 6 || bytes.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) != -1 {
		clear(value)
		return nil, errors.New("인증 앱에 표시된 숫자 6자리를 입력하세요. init --first-admin --resume으로 이어갈 수 있습니다")
	}
	return value, nil
}

func readAdminInput(ctx context.Context, path, prompt string, limit int64) ([]byte, error) {
	if path == "" {
		return promptAdmin(ctx, prompt)
	}
	data, err := readSetupInput(path, limit+2)
	if err != nil {
		return nil, errors.New("입력 파일을 읽지 못했습니다. root 소유 0600 파일에 값 한 줄을 저장하세요")
	}
	data = bytes.TrimSuffix(data, []byte("\n"))
	data = bytes.TrimSuffix(data, []byte("\r"))
	if bytes.ContainsAny(data, "\r\n") {
		clear(data)
		return nil, errors.New("입력 파일에 값 한 줄만 저장하세요")
	}
	return data, nil
}

// Prompts, including the setup key, must not land in redirected logs.
func promptAdmin(ctx context.Context, prompt string) ([]byte, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, errors.New("대화형 터미널이 필요합니다. 파일 입력은 --password-file 또는 --totp-file을 사용하세요")
	}
	defer func() { _ = tty.Close() }()
	fd := int(tty.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, errors.New("터미널에서 입력을 시작하지 못했습니다")
	}
	defer func() { _ = term.Restore(fd, state) }()
	return readAdminTerminal(ctx, tty, prompt)
}

func readAdminTerminal(ctx context.Context, tty io.ReadWriter, prompt string) ([]byte, error) {
	// Read Ctrl+C in the same input loop as the password. A cancelled
	// canonical read must not consume the next prompt's input on resume.
	done := make(chan struct{})
	var value string
	var err error
	go func() {
		value, err = term.NewTerminal(tty, "").ReadPassword(prompt + " > ")
		close(done)
	}()
	select {
	case <-ctx.Done():
	case <-done:
		if err == nil {
			return []byte(value), nil
		}
	}
	_, _ = fmt.Fprint(tty, "\r\n")
	return nil, errors.New("입력을 중단했습니다. init --first-admin --status로 다음 단계를 확인하세요")
}
