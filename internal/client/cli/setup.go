package cli

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

const (
	setupToken  = "/etc/codename/setup-token"
	setupKit    = "/etc/codename/recovery-master.age"
	setupSocket = "/run/codename/bootstrap/local.sock"
)

var setupExcludedFlags = []string{"context", "server", "org", "project", "environment"}

// Only codename-server has access to the API role and the local setup
// protocol. Use its file interface even on a TTY: its own interactive
// prompt includes the authenticator key.
type setupHost struct {
	token, kit, runDir string
	invoke             func(context.Context, ...string) ([]byte, error)
}

func installedSetupHost() (setupHost, error) {
	if runtime.GOOS != "linux" || os.Getuid() != 0 || os.Geteuid() != 0 {
		return setupHost{}, issue(errcode.CLI001, "setup.root", "").hint("setup.help")
	}
	api, err := user.Lookup("codename-api")
	if err != nil || api.Uid == "0" {
		return setupHost{}, setupFailed()
	}
	host := setupHost{token: setupToken, kit: setupKit, runDir: "/run"}
	host.invoke = func(ctx context.Context, action ...string) ([]byte, error) {
		args := append([]string{"init", "--first-admin", "--api-uid", api.Uid, "--socket", setupSocket, "--setup-token-file", setupToken}, action...)
		program, err := execargv.Approve(execargv.Policy{
			Path: "/usr/local/bin/codename-server", Directory: "/", Timeout: 30 * time.Second, MaxOutput: 16 << 10,
			AllowArgs: func(input []string) bool { return slices.Equal(input, args) },
		})
		if err != nil {
			return nil, err
		}
		result, err := program.Run(ctx, nil, args...)
		clear(result.Stderr)
		return result.Stdout, err
	}
	return host, nil
}

type setupInput struct {
	account, password, totp, uri string
	resume, status               bool
}

type setupProgress struct {
	Phase             string     `json:"phase"`
	Next              string     `json:"next"`
	ExpiresAt         *time.Time `json:"expiresAt,omitempty"`
	PendingFile       string     `json:"pendingFile,omitempty"`
	RecoveryCodesFile string     `json:"recoveryCodesFile,omitempty"`
}

func (s *session) setupCommand(ctx context.Context, open func() (setupHost, error)) *cobra.Command {
	var in setupInput
	cmd := &cobra.Command{
		Use: "setup", Short: s.t("setup.summary"),
		Example: "  sudo codename setup --status\n  sudo codename setup --account owner\n  sudo codename setup --resume\n" +
			"  sudo codename setup --account owner --password-file /run/first-admin/password --totp-uri-file /run/first-admin/authenticator.uri --non-interactive -o json\n" +
			"  sudo codename setup --resume --totp-file /run/first-admin/code --non-interactive -o json",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return usageIssue(cmd)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := s.setOutput(""); err != nil {
				return err
			}
			if !in.valid(cmd) || s.output == "ndjson" {
				return usageIssue(cmd)
			}
			host, err := open()
			if err != nil {
				return err
			}
			progress, err := s.setupAdmin(ctx, cmd, host, in)
			if err != nil {
				return err
			}
			return s.showSetup(host, in, progress)
		},
	}
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, _ error) error { return usageIssue(cmd) })
	flags := cmd.Flags()
	flags.BoolVar(&in.status, "status", false, s.t("setup.status"))
	flags.BoolVar(&in.resume, "resume", false, s.t("setup.resume"))
	flags.StringVar(&in.account, "account", "", s.t("setup.account"))
	flags.StringVar(&in.password, "password-file", "", s.t("setup.password-file"))
	flags.StringVar(&in.totp, "totp-file", "", s.t("setup.totp-file"))
	flags.StringVar(&in.uri, "totp-uri-file", "", s.t("setup.uri-file"))
	return cmd
}

func (in setupInput) valid(cmd *cobra.Command) bool {
	flags := cmd.Flags()
	for _, key := range setupExcludedFlags {
		if flags.Changed(key) {
			return false
		}
	}
	for _, key := range []string{"password-file", "totp-file", "totp-uri-file"} {
		path, _ := flags.GetString(key)
		if flags.Changed(key) && (!filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" || validate.Text(path, 4096) != nil) {
			return false
		}
	}
	if flags.Changed("account") && (in.account == "" || len(in.account) > 254 || !utf8.ValidString(in.account) ||
		strings.IndexFunc(in.account, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0) {
		return false
	}
	switch {
	case in.status:
		return !in.resume && in.account == "" && in.password == "" && in.totp == "" && in.uri == ""
	case in.resume:
		return in.account == "" && in.password == "" && in.uri == ""
	default:
		return in.account != "" && in.totp == "" && (in.uri == "" || in.password != "")
	}
}

func setupFailed() *failure {
	return issue(errcode.PLATFORM001, "setup.failed", "").hint("setup.help")
}

func (host setupHost) call(ctx context.Context, args ...string) (setupProgress, error) {
	raw, err := host.invoke(ctx, args...)
	defer clear(raw)
	var p setupProgress
	if ctx.Err() != nil {
		return p, issue(errcode.CLI002, "wait", "").hint("setup.help")
	}
	// Never relay child output, arbitrary paths or errors to the console.
	if err != nil || json.Unmarshal(raw, &p, json.RejectUnknownMembers(true)) != nil || !host.validProgress(p) {
		return setupProgress{}, setupFailed()
	}
	return p, nil
}

func (host setupHost) validProgress(p setupProgress) bool {
	switch p.Next {
	case "begin", "renew":
		return p.Phase == "Pending" && p.ExpiresAt == nil && p.PendingFile == "" && p.RecoveryCodesFile == ""
	case "verify":
		return p.Phase == "Pending" && p.ExpiresAt != nil && !p.ExpiresAt.IsZero() &&
			p.PendingFile == host.token+".pending" && p.RecoveryCodesFile == ""
	case "done":
		return p.Phase == "Ready" && p.ExpiresAt == nil && p.PendingFile == "" &&
			(p.RecoveryCodesFile == "" || p.RecoveryCodesFile == host.token+".recovery-codes")
	default:
		return false
	}
}

func (s *session) setupAdmin(ctx context.Context, cmd *cobra.Command, host setupHost, in setupInput) (setupProgress, error) {
	p, err := host.call(ctx, "--status")
	if err != nil || in.status {
		return p, err
	}
	switch p.Next {
	case "done":
		// A lost completion response can leave the private pending record.
		// Ready cleanup never reads an input. Pass a non-regular file to
		// preclude an interactive server prompt if the state changes.
		if _, err := os.Lstat(host.token + ".pending"); !errors.Is(err, os.ErrNotExist) {
			return host.call(ctx, "--resume", "--totp-file", os.DevNull)
		}
		return p, nil
	case "renew":
		return p, issue(errcode.AUTH001, "setup.renew", "").hint("setup.help")
	case "begin":
		if in.resume {
			return p, issue(errcode.CLI001, "setup.begin", "").hint("setup.help")
		}
	}
	if _, err := os.Lstat(host.token + ".recovery-codes"); !errors.Is(err, os.ErrNotExist) {
		return p, issue(errcode.PLATFORM001, "setup.codes-busy", "").hint("setup.help")
	}
	if in.password != "" {
		return host.beginFromFile(ctx, cmd, in)
	}
	if in.totp != "" {
		return host.complete(ctx, in.totp)
	}
	if !s.promptEnabled() || s.ReadSecret == nil {
		return p, issue(errcode.CLI001, "setup.input", "").hint("setup.help")
	}
	if p.Next == "begin" {
		p, err = s.beginInteractive(ctx, host, in.account)
		if err != nil || p.Next == "done" {
			return p, err
		}
	}
	return s.verifyInteractive(ctx, host, in.account, p)
}

// An error can mean a rejected code, a local file error or a lost
// response. Only a read-only probe is safe after an uncertain completion.
func (host setupHost) complete(ctx context.Context, path string) (setupProgress, error) {
	result, err := host.call(ctx, "--resume", "--totp-file", path)
	if err == nil || ctx.Err() != nil {
		return result, err
	}
	state, probeErr := host.call(ctx, "--status")
	if probeErr == nil {
		switch state.Next {
		case "verify":
			return state, issue(errcode.AUTH003, "setup.retry-code", "").hint("setup.help")
		case "renew":
			return state, issue(errcode.AUTH001, "setup.renew", "").hint("setup.help")
		case "done":
			return state, issue(errcode.PLATFORM001, "setup.check-completion", "").hint("setup.help")
		}
	}
	return result, err
}

func (host setupHost) beginFromFile(ctx context.Context, cmd *cobra.Command, in setupInput) (setupProgress, error) {
	var output *secretOutput
	if in.uri != "" {
		if !execargv.TrustedDirectory(filepath.Dir(in.uri)) || in.uri == host.token || in.uri == host.kit ||
			in.uri == host.token+".pending" || in.uri == host.token+".recovery-codes" || in.uri == in.password {
			return setupProgress{}, issue(errcode.CLI001, "invalid", "--totp-uri-file")
		}
		var err error
		output, err = newSecretOutput(cmd, "totp-uri-file")
		if err != nil {
			return setupProgress{}, err
		}
		defer output.close()
	}
	p, err := host.call(ctx, "--account", in.account, "--password-file", in.password)
	if err != nil || p.Next != "verify" || output == nil {
		return p, err
	}
	uri, err := p.authenticatorURI(in.account)
	if err != nil {
		return p, err
	}
	return p, output.write(uri)
}

func (s *session) showSetup(host setupHost, in setupInput, p setupProgress) error {
	result := struct {
		setupProgress
		RecoveryKitFile string `json:"recoveryKitFile,omitempty"`
		TOTPURIFile     string `json:"totpURIFile,omitempty"`
	}{setupProgress: p}
	// The kit may already be off-host. Only report the installed file's
	// metadata; never open it or conflate it with the user's recovery codes.
	if info, err := os.Lstat(host.kit); err == nil && info.Mode() == 0o400 && info.Size() > 0 && validate.OwnedByUID(info, os.Geteuid()) {
		result.RecoveryKitFile = host.kit
	} else {
		_, _ = fmt.Fprintln(s.Stderr, s.t("setup.check-kit"))
	}
	switch p.Next {
	case "begin":
		_, _ = fmt.Fprintln(s.Stderr, s.t("setup.begin"))
	case "verify":
		result.TOTPURIFile = in.uri
		_, _ = fmt.Fprintln(s.Stderr, s.t("setup.verify"))
	case "renew":
		_, _ = fmt.Fprintln(s.Stderr, s.t("setup.renew"))
	case "done":
		if _, err := os.Lstat(host.token + ".pending"); !errors.Is(err, os.ErrNotExist) {
			_, _ = fmt.Fprintln(s.Stderr, s.t("setup.cleanup-pending"))
		}
		if p.RecoveryCodesFile == "" {
			_, _ = fmt.Fprintln(s.Stderr, s.t("setup.check-codes"))
		}
		_, _ = fmt.Fprintln(s.Stderr, s.t("setup.done"))
	}
	return s.writeValue(result, nil)
}

func (p setupProgress) authenticatorURI(account string) (string, error) {
	if p.Next != "verify" || !execargv.TrustedDirectory(filepath.Dir(p.PendingFile)) {
		return "", setupFailed()
	}
	root, err := os.OpenRoot(filepath.Dir(p.PendingFile))
	if err != nil {
		return "", setupFailed()
	}
	defer func() { _ = root.Close() }()
	file, info, err := validate.OpenRegular(root, filepath.Base(p.PendingFile))
	if err != nil {
		return "", setupFailed()
	}
	defer func() { _ = file.Close() }()
	if info.Mode() != 0o600 || !validate.OwnedByUID(info, os.Geteuid()) {
		return "", setupFailed()
	}
	const maxPending = 16 << 10
	data, err := io.ReadAll(io.LimitReader(file, maxPending+1))
	defer clear(data)
	var pending struct {
		Account   string    `json:"account"`
		URI       string    `json:"totpURI"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	if err != nil || len(data) > maxPending || json.Unmarshal(data, &pending) != nil ||
		account != "" && account != pending.Account || !pending.ExpiresAt.Equal(*p.ExpiresAt) {
		return "", setupFailed()
	}
	uri, err := url.Parse(pending.URI)
	if err != nil || uri.Scheme != "otpauth" || uri.Host != "totp" || uri.User != nil || uri.Query().Get("secret") == "" {
		return "", setupFailed()
	}
	return pending.URI, nil
}

// withSetupFile keeps interactive inputs in a short-lived owner-only file
// under /run. Neither stdin nor argv of the child contains the secret.
func (host setupHost) withSetupFile(value []byte, use func(string) error) (err error) {
	if !execargv.TrustedDirectory(host.runDir) {
		return setupFailed()
	}
	file, err := os.CreateTemp(host.runDir, ".codename-setup-*")
	if err != nil {
		return setupFailed()
	}
	defer func() {
		if os.Remove(file.Name()) != nil {
			err = issue(errcode.PLATFORM001, "setup.cleanup", "").hint("setup.help")
		}
	}()
	_, writeErr := file.Write(value)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		return setupFailed()
	}
	return use(file.Name())
}

func (s *session) beginInteractive(ctx context.Context, host setupHost, account string) (p setupProgress, err error) {
	password, err := s.ReadSecret(ctx, s.t("setup.password"))
	defer clear(password)
	if err != nil || !utf8.Valid(password) || utf8.RuneCount(password) < 12 || len(password) > 1024 || bytes.ContainsAny(password, "\r\n") {
		return p, issue(errcode.CLI001, "setup.password-invalid", "").hint("setup.help")
	}
	again, err := s.ReadSecret(ctx, s.t("setup.repeat"))
	defer clear(again)
	if err != nil || !bytes.Equal(password, again) {
		return p, issue(errcode.CLI001, "setup.password-invalid", "").hint("setup.help")
	}
	err = host.withSetupFile(password, func(path string) error {
		p, err = host.call(ctx, "--account", account, "--password-file", path)
		return err
	})
	return p, err
}

func (s *session) verifyInteractive(ctx context.Context, host setupHost, account string, p setupProgress) (setupProgress, error) {
	uri, err := p.authenticatorURI(account)
	if err != nil {
		return p, err
	}
	promptCtx, cancel := context.WithDeadline(ctx, *p.ExpiresAt)
	defer cancel()
	var code []byte
	err = host.withSetupFile([]byte(uri+"\n"), func(path string) error {
		code, err = s.ReadSecret(promptCtx, fmt.Sprintf(s.t("setup.code"), path, p.ExpiresAt.Format(time.RFC3339)))
		if errors.Is(promptCtx.Err(), context.DeadlineExceeded) {
			return issue(errcode.AUTH001, "setup.renew", "").hint("setup.help")
		}
		if err != nil || !totpPattern.Match(code) {
			return issue(errcode.AUTH003, "mfa", "").hint("setup.help")
		}
		return nil
	})
	defer clear(code)
	if err != nil {
		return p, err
	}
	err = host.withSetupFile(code, func(path string) error {
		p, err = host.complete(ctx, path)
		return err
	})
	return p, err
}
