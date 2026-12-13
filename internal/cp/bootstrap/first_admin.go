package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/cp/local/roleexec"
	"github.com/codename-dev/codename/internal/cp/rest"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

const firstAdminUsage = "       codename-server init --first-admin --api-uid UID --socket PATH [--setup-token-file PATH]\n" +
	"           (--account NAME [--password-file PATH] | --resume [--totp-file PATH] | --status)"

const firstAdminHelper = "first-admin-request"

var (
	errRenewSetup  = errors.New("설정 토큰이 없거나 등록 시간이 지났습니다. 설치 호스트에서 init --resume으로 토큰을 다시 발급하고 등록을 시작하세요")
	errAdminFile   = errors.New("등록 파일을 확인할 수 없습니다. 설정 토큰 경로, 소유자와 권한을 확인하세요")
	errAdminStatus = errors.New("설치 상태를 확인할 수 없습니다. API 실행 상태와 --api-uid, --socket을 확인하세요")
)

type firstAdmin struct {
	apiUID                                             int
	socket, tokenFile, account, passwordFile, totpFile string
	resume, status                                     bool
	runAs                                              func(context.Context, int, []string, []byte) ([]byte, error)
}

type adminProgress struct {
	Phase             string     `json:"phase"`
	Next              string     `json:"next"`
	ExpiresAt         *time.Time `json:"expiresAt,omitempty"`
	PendingFile       string     `json:"pendingFile,omitempty"`
	RecoveryCodesFile string     `json:"recoveryCodesFile,omitempty"`
	cleanupPending    bool
}

// The setup credential is consumed at begin but also binds complete. Keep
// it only in the private pending record until completion or renewal.
type adminPending struct {
	rest.LocalChallenge
	Socket  string `json:"socket"`
	APIUID  int    `json:"apiUid"`
	Account string `json:"account"`
	Token   string `json:"setupToken"`
}

func runFirstAdmin(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg := firstAdmin{runAs: roleexec.RunWithInput}
	if err := cfg.parse(args); err != nil {
		_, _ = fmt.Fprintln(stderr, firstAdminUsage)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if os.Getuid() != 0 || os.Geteuid() != 0 {
		_, _ = fmt.Fprintln(stderr, "설치 호스트의 root로 첫 관리자 등록을 실행하세요.")
		return 2
	}
	progress, err := cfg.run(ctx)
	if errors.Is(err, errSetupFile) {
		err = errors.New("설정 폴더를 열거나 잠글 수 없습니다. 다른 초기화 작업이 끝났는지, 폴더 권한이 올바른지 확인하세요")
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s.\n", err)
		return 1
	}
	return progress.write(stdout, stderr)
}

func (progress adminProgress) write(stdout, stderr io.Writer) int {
	if json.NewEncoder(stdout).Encode(progress) != nil {
		_, _ = fmt.Fprintln(stderr, "등록 결과를 출력하지 못했습니다. init --first-admin --status로 현재 상태를 확인하세요.")
		return 1
	}
	switch progress.Next {
	case "begin":
		_, _ = fmt.Fprintln(stderr, "첫 관리자 등록 전입니다. --account로 계정 이름을 지정하세요.")
	case "verify":
		_, _ = fmt.Fprintln(stderr, "인증 앱 등록을 기다립니다. init --first-admin --resume으로 이어가세요. 파일 입력에는 --totp-file을 함께 지정하세요.")
	case "renew":
		_, _ = fmt.Fprintf(stderr, "%s.\n", errRenewSetup)
	case "done":
		_, _ = fmt.Fprintln(stderr, "첫 관리자 등록이 완료됐습니다.")
		if progress.cleanupPending {
			_, _ = fmt.Fprintln(stderr, "임시 등록 파일 정리가 필요합니다. init --first-admin --resume을 실행하세요. 인증 번호는 필요하지 않습니다.")
		}
		if progress.RecoveryCodesFile == "" {
			_, _ = fmt.Fprintln(stderr, "이 경로에서 복구 코드 10개가 담긴 파일을 확인하지 못했습니다. 기존 보관 장소를 확인하세요. 완료된 등록의 코드는 다시 발급되지 않습니다.")
		} else {
			_, _ = fmt.Fprintln(stderr, "복구 코드를 설치 호스트 밖에 안전하게 보관하세요.")
		}
	}
	return 0
}

func (cfg *firstAdmin) parse(args []string) error {
	flags := flag.NewFlagSet("init --first-admin", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.IntVar(&cfg.apiUID, "api-uid", 0, "API UID")
	flags.StringVar(&cfg.socket, "socket", os.Getenv("CODENAME_BOOTSTRAP_SOCKET"), "local bootstrap socket")
	flags.StringVar(&cfg.tokenFile, "setup-token-file", setupTokenPath, "private setup token file")
	flags.StringVar(&cfg.account, "account", "", "first administrator account")
	flags.StringVar(&cfg.passwordFile, "password-file", "", "private password file")
	flags.StringVar(&cfg.totpFile, "totp-file", "", "private TOTP file")
	flags.BoolVar(&cfg.resume, "resume", false, "continue TOTP verification")
	flags.BoolVar(&cfg.status, "status", false, "show the next registration step")
	if err := flags.Parse(args); err != nil {
		return err
	}
	// An empty file argument from an installer must never start a terminal prompt.
	empty := false
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = true
		}
	})
	if empty || flags.NArg() != 0 || cfg.apiUID <= 0 || uint64(cfg.apiUID) >= 1<<32-1 || !setupPath(cfg.socket) || !setupPath(cfg.tokenFile) {
		return errInitialSetup
	}
	for _, path := range []string{cfg.passwordFile, cfg.totpFile} {
		if path != "" && (!setupPath(path) || path == cfg.tokenFile || path == cfg.tokenFile+".pending" || path == cfg.tokenFile+".recovery-codes") {
			return errInitialSetup
		}
	}
	switch {
	case cfg.status && !cfg.resume && cfg.account == "" && cfg.passwordFile == "" && cfg.totpFile == "":
	case !cfg.status && cfg.resume && cfg.account == "" && cfg.passwordFile == "":
	case !cfg.status && !cfg.resume && cfg.totpFile == "" && validAdminAccount(cfg.account):
	default:
		return errInitialSetup
	}
	return nil
}

func validAdminAccount(account string) bool {
	return account != "" && len(account) <= 254 && utf8.ValidString(account) &&
		strings.IndexFunc(account, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) == -1
}

// The socket accepts the API UID, while the setup files stay with root.
// This helper receives one bounded request on its private stdin pipe.
func runFirstAdminHelper(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) int {
	if len(args) != 1 || !setupPath(args[0]) || os.Geteuid() == 0 || !adminPipe(stdin) || !adminPipe(stdout) {
		return 2
	}
	const maximum = 16 << 10
	data, err := io.ReadAll(io.LimitReader(stdin, maximum+1))
	defer clear(data)
	var req rest.LocalSetupRequest
	if err != nil || len(data) > maximum || json.Unmarshal(data, &req) != nil || req.Token == "" {
		return 2
	}
	if json.NewEncoder(stdout).Encode(rest.SubmitLocalSetup(ctx, args[0], req)) != nil {
		return 1
	}
	return 0
}

func adminPipe(stream any) bool {
	file, ok := stream.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeNamedPipe != 0
}

func (cfg firstAdmin) ready(ctx context.Context) (bool, error) {
	body, err := cfg.runAs(ctx, cfg.apiUID, []string{"status", "--socket", cfg.socket}, nil)
	var state struct {
		Phase string `json:"phase"`
	}
	if err != nil || json.Unmarshal(body, &state) != nil || (state.Phase != "Pending" && state.Phase != "Ready") {
		return false, errAdminStatus
	}
	return state.Phase == "Ready", nil
}

func (cfg firstAdmin) submit(ctx context.Context, req rest.LocalSetupRequest) (rest.LocalSetupReply, error) {
	input, err := json.Marshal(req)
	if err != nil {
		return rest.LocalSetupReply{}, errAdminFile
	}
	defer clear(input)
	data, err := cfg.runAs(ctx, cfg.apiUID, []string{"init", firstAdminHelper, cfg.socket}, input)
	defer clear(data)
	var reply rest.LocalSetupReply
	if err != nil || json.Unmarshal(data, &reply) != nil {
		return reply, errors.New("응답을 받지 못했습니다. init --first-admin --status로 등록 상태를 확인하세요")
	}
	if reply.Code == "" {
		return reply, nil
	}
	if guidance, ok := adminErrors[reply.Code]; ok {
		return reply, guidance
	}
	return reply, errors.New("등록 결과를 확인할 수 없습니다. init --first-admin --status로 상태를 확인하세요")
}

var adminErrors = map[errcode.Code]error{
	errcode.AUTH001: errRenewSetup,
	errcode.AUTH003: errors.New("인증 번호가 맞지 않습니다. 인증 앱의 새 번호로 init --first-admin --resume을 실행하세요"),
	errcode.AUTH004: errors.New("등록 요청이 너무 많습니다. 잠시 뒤 다시 시도하세요"),
	errcode.REQ006:  errors.New("계정 이름과 비밀번호 또는 인증 번호의 형식을 확인하세요"),
}

func (cfg firstAdmin) run(ctx context.Context) (progress adminProgress, err error) {
	if cfg.status {
		// Keep status available while the interactive installer waits for MFA.
		dir, err := openSigningDirectory(filepath.Dir(cfg.tokenFile))
		if err != nil {
			return adminProgress{}, errAdminFile
		}
		defer func() { _ = dir.Close() }()
		return cfg.register(ctx, adminFiles{dir: dir, token: filepath.Base(cfg.tokenFile)})
	}
	err = withSetupLock(cfg.tokenFile, func(dir *os.Root, lock *os.File) error {
		files := adminFiles{dir: dir, lock: lock, token: filepath.Base(cfg.tokenFile)}
		var runErr error
		progress, runErr = cfg.register(ctx, files)
		return runErr
	})
	return progress, err
}

func (cfg firstAdmin) register(ctx context.Context, files adminFiles) (adminProgress, error) {
	ready, err := cfg.ready(ctx)
	if err != nil {
		return adminProgress{}, err
	}
	if ready {
		return cfg.done(files)
	}
	token, pending, err := cfg.load(files)
	if err != nil {
		return adminProgress{}, err
	}
	if cfg.status {
		return cfg.progress(token, pending), nil
	}
	if pending == nil {
		if token == "" {
			return adminProgress{}, errRenewSetup
		}
		if cfg.resume {
			return adminProgress{}, errors.New("진행 중인 등록이 없습니다. --account로 등록을 시작하세요")
		}
		pending, err = cfg.begin(ctx, files, token)
		if err != nil {
			return adminProgress{}, err
		}
	} else if !cfg.resume && pending.Account != cfg.account {
		return adminProgress{}, errors.New("다른 계정의 등록이 진행 중입니다. init --first-admin --resume으로 이어가세요")
	}
	if cfg.passwordFile != "" {
		return cfg.progress("", pending), nil
	}
	return cfg.complete(ctx, files, pending)
}

func (cfg firstAdmin) progress(token string, pending *adminPending) adminProgress {
	status := adminProgress{Phase: "Pending", Next: "renew"}
	if pending != nil {
		status.Next, status.PendingFile, status.ExpiresAt = "verify", cfg.tokenFile+".pending", &pending.ExpiresAt
	} else if token != "" {
		status.Next = "begin"
	}
	return status
}

func (cfg firstAdmin) begin(ctx context.Context, files adminFiles, token string) (*adminPending, error) {
	password, err := adminPassword(ctx, cfg.passwordFile)
	if err != nil {
		return nil, err
	}
	defer clear(password)
	var pending adminPending
	err = saveSetupToken(files.dir, files.token+".pending", func() (secretvalue.Value, error) {
		reply, err := cfg.submit(ctx, rest.LocalSetupRequest{Token: token, Account: cfg.account, Password: string(password)})
		if err != nil {
			return secretvalue.Value{}, err
		}
		if reply.Challenge == nil || !validAdminChallenge(*reply.Challenge) || !reply.Challenge.ExpiresAt.After(time.Now()) {
			return secretvalue.Value{}, errRenewSetup
		}
		pending = adminPending{LocalChallenge: *reply.Challenge, Token: token, Socket: cfg.socket, APIUID: cfg.apiUID, Account: cfg.account}
		data, err := json.Marshal(pending)
		defer clear(data)
		return secretvalue.New(data), err
	})
	if err != nil {
		// A successful begin consumed the token even if publishing the
		// pending record failed. Do not offer another begin with it.
		if pending.Token != "" {
			err = fmt.Errorf("임시 등록 파일을 저장하지 못했습니다. 디스크 공간과 폴더 권한을 확인하세요. %w", errRenewSetup)
		}
		if errors.Is(err, errRenewSetup) {
			return nil, errors.Join(err, files.remove(files.token))
		}
		return nil, err
	}
	if files.lock.Sync() != nil || files.remove(files.token) != nil {
		return nil, errAdminFile
	}
	return &pending, nil
}

func (cfg firstAdmin) complete(ctx context.Context, files adminFiles, pending *adminPending) (adminProgress, error) {
	if err := files.checkRecoveryDestination(); err != nil {
		return adminProgress{}, err
	}
	promptCtx, cancel := context.WithDeadline(ctx, pending.ExpiresAt)
	defer cancel()
	code, err := adminTOTP(promptCtx, cfg.totpFile, pending)
	defer clear(code)
	if !pending.ExpiresAt.After(time.Now()) {
		return adminProgress{}, errors.Join(errRenewSetup, files.remove(files.token+".pending"))
	}
	if err != nil {
		return adminProgress{}, err
	}
	// The file may have appeared while the operator was enrolling the key.
	if err := files.checkRecoveryDestination(); err != nil {
		return adminProgress{}, err
	}
	completed := false
	err = saveSetupToken(files.dir, files.token+".recovery-codes", func() (secretvalue.Value, error) {
		reply, err := cfg.submit(ctx, rest.LocalSetupRequest{Token: pending.Token, ChallengeID: work.ID(pending.ChallengeId), TOTP: string(code)})
		if err != nil {
			return secretvalue.Value{}, err
		}
		value, err := adminRecoveryCodes(reply)
		if err != nil {
			return secretvalue.Value{}, err
		}
		completed = true
		return value, nil
	})
	if err != nil {
		if !completed {
			completed, _ = cfg.ready(ctx)
		}
		if completed {
			_, cleanupErr := cfg.done(files)
			return adminProgress{}, errors.Join(errors.New("첫 관리자 등록은 완료됐지만 복구 코드 저장을 확인하지 못했습니다. 같은 등록으로 코드를 다시 받을 수 없습니다"), cleanupErr)
		}
		if errors.Is(err, errRenewSetup) {
			return adminProgress{}, errors.Join(err, files.remove(files.token+".pending"))
		}
		return adminProgress{}, err
	}
	if files.lock.Sync() != nil {
		return adminProgress{}, errors.New("등록은 완료됐지만 복구 코드 파일을 디스크에 기록했는지 확인할 수 없습니다")
	}
	return cfg.done(files)
}

func adminRecoveryCodes(reply rest.LocalSetupReply) (secretvalue.Value, error) {
	if reply.Result == nil || reply.Result.SubjectRef == [16]byte{} || len(reply.Result.RecoveryCodes) != adminRecoveryCount {
		return secretvalue.Value{}, errAdminFile
	}
	var output bytes.Buffer
	defer func() { clear(output.Bytes()) }()
	for _, value := range reply.Result.RecoveryCodes {
		if !validAdminRecoveryCode([]byte(value)) {
			return secretvalue.Value{}, errAdminFile
		}
		output.WriteString(value + "\n")
	}
	return secretvalue.New(output.Bytes()), nil
}
