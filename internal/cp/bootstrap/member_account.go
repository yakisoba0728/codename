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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"golang.org/x/term"
)

const (
	memberAccountUsage = "usage: codename-server member-account --administrator NAME --account NAME"
	memberAccountRoot  = "/etc/codename"
	memberAccountDSN   = memberAccountRoot + "/db/initial/api.dsn"
	memberAccountKey   = memberAccountRoot + "/api/identity.key"
)

type accountNames struct{ admin, account string }

func parseAccountNames(args []string) (accountNames, error) {
	var names accountNames
	flags := flag.NewFlagSet("member-account", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&names.admin, "administrator", "", "")
	flags.StringVar(&names.account, "account", "", "")
	if err := flags.Parse(args); err != nil {
		return names, err
	}
	if flags.NArg() != 0 || !validAdminAccount(names.admin) || !validAdminAccount(names.account) || names.admin == names.account {
		return accountNames{}, errUsage
	}
	return names, nil
}

func runMemberAccount(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	names, err := parseAccountNames(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, memberAccountUsage)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if os.Getuid() <= 0 || os.Getuid() != os.Geteuid() {
		_, _ = fmt.Fprintln(stderr, "설치 호스트의 API 서비스 계정으로 실행하세요.")
		return 2
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil || !term.IsTerminal(int(tty.Fd())) {
		if tty != nil {
			_ = tty.Close()
		}
		_, _ = fmt.Fprintln(stderr, "비밀번호, 인증 키와 복구 코드를 보호하려면 전용 터미널이 필요합니다.")
		return 2
	}
	defer func() { _ = tty.Close() }()
	created, err := registerMemberAccount(ctx, names)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "계정 등록을 확인할 수 없습니다. 설치 역할, 관리자 인증, 새 계정 이름과 인증 번호를 확인하세요.")
		return 1
	}
	if err := displayMemberRecovery(tty, created); err != nil {
		_, _ = fmt.Fprintln(stderr, "계정이 생성됐지만 복구 코드 표시를 완료하지 못했습니다. 기존 계정을 다시 등록하지 마세요.")
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(map[string]string{"userRef": work.ID(created.Subject).String()}); err != nil {
		return 1
	}
	return 0
}

// Trust only the installation's root-owned role assignment and fixed files.
// Never interpret shell expressions or accept an alternate directory, DSN,
// installer key, preselected user ID, MFA seed or password hash.
func memberInstallation(peers, api []byte, uid int) (work.ID, error) {
	expected := map[string]string{"CODENAME_API_UID": strconv.Itoa(uid), "CODENAME_DATABASE_DSN_FILE": memberAccountDSN,
		"CODENAME_IDENTITY_KEY_FILE": memberAccountKey, "CODENAME_INSTALLATION_ID": ""}
	seen := make(map[string]bool, len(expected))
	var installation work.ID
	for i, data := range [][]byte{peers, api} {
		for line := range strings.SplitSeq(string(data), "\n") {
			key, value, ok := strings.Cut(line, "=")
			want, known := expected[key]
			if !known {
				continue
			}
			if !ok || seen[key] || (i == 0) != (key == "CODENAME_API_UID") {
				return work.ID{}, errAPIConfiguration
			}
			if key == "CODENAME_INSTALLATION_ID" {
				id, err := work.ParseID(value)
				if err != nil || id == (work.ID{}) {
					return work.ID{}, errAPIConfiguration
				}
				installation = id
			} else if value != want {
				return work.ID{}, errAPIConfiguration
			}
			seen[key] = true
		}
	}
	if len(expected) != len(seen) || uid <= 0 {
		return work.ID{}, errAPIConfiguration
	}
	return installation, nil
}

func configuredMemberInstallation(uid int) (work.ID, error) {
	root, err := os.OpenRoot(memberAccountRoot)
	if err != nil {
		return work.ID{}, err
	}
	defer func() { _ = root.Close() }()
	file, info, err := validate.OpenRegular(root, "peers.env")
	if err != nil {
		return work.ID{}, err
	}
	defer func() { _ = file.Close() }()
	if !validate.OwnedByRoot(info) || info.Mode() != 0o644 || info.Size() <= 0 || info.Size() > 16384 {
		return work.ID{}, errAPIConfiguration
	}
	peers, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil || int64(len(peers)) != info.Size() {
		return work.ID{}, errAPIConfiguration
	}
	api, err := readSecretKeyFile(memberAccountRoot+"/api/environment", uid, 16384)
	if err != nil {
		return work.ID{}, err
	}
	defer clear(api)
	return memberInstallation(peers, api, uid)
}

func registerMemberAccount(ctx context.Context, names accountNames) (identity.BootstrapResult, error) {
	uid := os.Geteuid()
	installation, err := configuredMemberInstallation(uid)
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	db, err := os.OpenRoot(memberAccountRoot + "/db/initial")
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	defer func() { _ = db.Close() }()
	dsn, err := readInitialCredential(db, "api.dsn", uid)
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	store, err := postgres.Open(ctx, dsn, postgres.API, 2)
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	defer store.Close()
	data, err := readSecretKeyFile(memberAccountKey, uid, 32)
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	defer clear(data)
	_, auth, key, err := newAPIIdentity(store, installation, data)
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	defer key.Destroy()
	return promptMemberRegistration(ctx, auth, names)
}

func promptMemberRegistration(ctx context.Context, auth *identity.Service, names accountNames) (identity.BootstrapResult, error) {
	request, err := (id.Random{}).New()
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	admin, err := promptAdmin(ctx, "기존 관리자 비밀번호")
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	adminPassword := secretvalue.New(admin)
	clear(admin)
	challenge, err := auth.BeginLogin(ports.WithRequestID(ctx, model.RequestID(request)), names.admin, adminPassword)
	adminPassword.Destroy()
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	defer challenge.Token.Destroy()
	password, err := newAccountPassword(ctx)
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	defer password.Destroy()
	request, err = (id.Random{}).New()
	if err != nil {
		return identity.BootstrapResult{}, err
	}
	return auth.RegisterLocalAccount(ports.WithRequestID(ctx, model.RequestID(request)), challenge.Token, names.account, password,
		func(uri secretvalue.Value) (identity.LocalAccountProof, error) {
			return promptMemberProof(ctx, names.account, uri, challenge.ExpiresAt)
		})
}

func newAccountPassword(ctx context.Context) (secretvalue.Value, error) {
	first, err := promptAdmin(ctx, "새 계정 비밀번호 (12자 이상)")
	defer clear(first)
	if err != nil || !utf8.Valid(first) || utf8.RuneCount(first) < 12 || len(first) > 1024 {
		return secretvalue.Value{}, errAPIConfiguration
	}
	again, err := promptAdmin(ctx, "새 계정 비밀번호 확인")
	defer clear(again)
	if err != nil || !bytes.Equal(first, again) {
		return secretvalue.Value{}, errAPIConfiguration
	}
	return secretvalue.New(first), nil
}

func promptMemberProof(ctx context.Context, account string, uri secretvalue.Value, expires time.Time) (identity.LocalAccountProof, error) {
	var proof identity.LocalAccountProof
	err := uri.Reveal(func(raw []byte) error {
		key := adminSecret(string(raw))
		if key == "" {
			return errAPIConfiguration
		}
		prompt := fmt.Sprintf("새 계정 %s의 인증 앱에 시간 기반 키 %s 등록 (만료 %s)\r\n새 계정 인증 번호", account, key, expires.Local().Format(time.RFC3339))
		code, err := promptAdmin(ctx, prompt)
		defer clear(code)
		if err != nil {
			return err
		}
		proof.NewAccount = secretvalue.New(code)
		return nil
	})
	if err != nil {
		return proof, err
	}
	code, err := promptAdmin(ctx, "기존 관리자의 새 인증 번호")
	defer clear(code)
	if err == nil {
		proof.Administrator = secretvalue.New(code)
	}
	return proof, err
}

func displayMemberRecovery(tty io.Writer, created identity.BootstrapResult) error {
	defer func() {
		for _, code := range created.RecoveryCodes {
			code.Destroy()
		}
	}()
	if _, err := fmt.Fprintln(tty, "새 계정 복구 코드 10개입니다. 별도로 안전하게 보관하세요. 조직 권한은 초대 수락 후에 부여됩니다."); err != nil {
		return err
	}
	for _, code := range created.RecoveryCodes {
		if err := code.Reveal(func(raw []byte) error {
			_, err := fmt.Fprintf(tty, "%s\n", raw)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
