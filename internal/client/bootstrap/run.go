package bootstrap

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/codename-dev/codename/api/openapi"
	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/client/mcp"
	"github.com/codename-dev/codename/internal/client/rest"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"golang.org/x/term"
)

type ServeStdio func(context.Context, io.Reader, *rest.Client, []string) error

type Options struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	ConfigDir      string
	Version        string
	MCP            ServeStdio
	MCPSpec        io.Reader
	MCPToolsets    []string
	language       string
}

func Run(ctx context.Context, args []string, options Options) int {
	return run(ctx, args, options, osCredentials())
}

func run(ctx context.Context, args []string, options Options, credentials credentialStore) int {
	if options.Getenv == nil {
		options.Getenv = os.Getenv
	}
	if options.Stdout == nil {
		options.Stdout = io.Discard
	}
	if options.Stderr == nil {
		options.Stderr = io.Discard
	}
	if options.ConfigDir == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			options.ConfigDir = filepath.Join(dir, "codename")
		}
	}
	options.language = cli.Language(args, options.Getenv)
	localArgs := withoutLanguageFlag(args)
	store := &contextStore{dir: options.ConfigDir}
	switch {
	case len(localArgs) > 0 && (localArgs[0] == "doctor" || localArgs[0] == "support-bundle"):
		return options.diagnostics(ctx, store, localArgs)
	case len(localArgs) > 0 && localArgs[0] == "mcp":
		return options.mcp(ctx, localArgs[1:], store, credentials)
	case slices.Equal(localArgs, []string{"context", "credential", "set", "--help"}):
		_, _ = fmt.Fprintln(options.Stdout, options.text("help.credential-usage"))
		return 0
	case slices.Equal(localArgs, []string{"context", "credential", "set"}):
		if _, err := selectContext(ctx, store, options.Getenv); err != nil {
			return options.fail(2, "bootstrap.context")
		}
		if err := credentials.save(ctx, store.selected, options.Getenv); err != nil {
			return options.fail(3, "bootstrap.keyring")
		}
		return 0
	default:
		return options.cli(ctx, args, store, credentials)
	}
}

func withoutLanguageFlag(args []string) []string {
	result := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--":
			return append(result, args[i:]...)
		case arg == "--lang" && i+1 < len(args):
			i++
		case strings.HasPrefix(arg, "--lang="):
		default:
			result = append(result, arg)
		}
	}
	return result
}

func (options Options) cli(ctx context.Context, args []string, store *contextStore, credentials credentialStore) int {
	var cleanups []func()
	defer func() {
		for _, closeIdle := range cleanups {
			closeIdle()
		}
	}()
	wiring := options.cliWiring(store, credentials, func(closeIdle func()) {
		cleanups = append(cleanups, closeIdle)
	})
	options.attachTerminal(&wiring)
	exit := cli.Run(ctx, args, wiring)
	options.localCLIHelp(ctx, withoutLanguageFlag(args), wiring, exit)
	return exit
}

func (options Options) cliWiring(store *contextStore, credentials credentialStore, addCleanup func(func())) cli.Options {
	return cli.Options{
		Stdin: options.Stdin, Stdout: options.Stdout, Stderr: options.Stderr,
		StdinTTY: terminal(options.Stdin),
		Getenv:   options.Getenv, Contexts: store, Version: options.Version, PrepareLogin: store.prepareLogin,
		SaveScope: store.saveScope,
		SaveSession: func(ctx context.Context, saved cli.SavedContext, link cli.Connection, value secretvalue.Value) error {
			return store.saveSession(ctx, saved, link, credentials, value)
		},
		ClearSession: func(_ context.Context, _ cli.SavedContext) error {
			return credentials.forgetSession(store.selected)
		},
		ReadTOTP: options.actionTOTPPrompt,
		SaveToken: func(_ context.Context, link cli.Connection, ref string, value secretvalue.Value) error {
			if !validContextKey(ref) || ref == store.selected.CredentialRef {
				return errCredential
			}
			entry := contextEntry{Server: link.Origin, Organization: link.Organization, CredentialRef: ref}
			return credentials.put(entry, value)
		},
		LoadCredential: func(ctx context.Context, ref string) (secretvalue.Value, error) {
			if ref != store.selected.CredentialRef {
				return secretvalue.Value{}, errCredential
			}
			return credentials.load(ctx, store.selected)
		},
		ConfirmChange: options.confirmChange,
		ReadJoinTOTP:  options.joinTOTPPrompt(),
		NewClient: func(ctx context.Context, connection cli.Connection) (rest.API, error) {
			origin, err := rest.Origin(connection.Origin)
			if err != nil {
				return nil, err
			}
			ca, err := store.connectionCA(connection, options.Getenv)
			if err != nil {
				return nil, rest.ErrCA
			}
			if connection.SSH.Endpoint != "" && os.MkdirAll(store.dir, 0o700) != nil {
				return nil, errContext
			}
			api, closeIdle, err := options.managementClient(ctx, connection.SSH, rest.Options{
				Server: origin, CAPEM: ca, Credential: connection.Credential,
				Language: connection.Language, Accept: connection.Accept,
			})
			if err != nil {
				return nil, err
			}
			store.sessionCA = ca
			addCleanup(closeIdle)
			return api, nil
		},
	}

}

func (options Options) localCLIHelp(ctx context.Context, localArgs []string, wiring cli.Options, exit int) {
	help := len(localArgs) == 0 || slices.Equal(localArgs, []string{"--help"}) || slices.Equal(localArgs, []string{"-h"})
	if help && exit == 0 {
		_, _ = fmt.Fprintln(options.Stdout, "  mcp serve\n  context credential set")
	}
	if exit == 2 && len(localArgs) == 1 && !strings.HasPrefix(localArgs[0], "-") {
		root := cli.New(ctx, wiring)
		if command, _, err := root.Find(localArgs); err != nil || command == root {
			_, _ = fmt.Fprintln(options.Stderr, options.text("help.short-usage"))
		}
	}
}

func terminal(value any) bool {
	file, ok := value.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func (options Options) confirmChange(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	_, _ = fmt.Fprintln(options.Stderr, options.text("help.confirm-prompt"))
	answer, err := bufio.NewReader(options.Stdin).ReadString('\n')
	answer = strings.TrimSpace(answer)
	return strings.EqualFold(answer, "y") || answer == "예", err
}

func selectContext(ctx context.Context, store *contextStore, getenv func(string) string) (cli.SavedContext, error) {
	name := getenv("CODENAME_CONTEXT")
	if name == "" {
		active, err := store.Active(ctx)
		if err != nil || active == "" {
			return cli.SavedContext{}, err
		}
		name = active
	}
	return store.Load(ctx, name)
}

func (options Options) fail(code int, message string) int {
	_, _ = fmt.Fprintln(options.Stderr, options.text(message))
	return code
}

func (options Options) text(key string) string { return cli.Text(options.language, key) }

var errMCP = errors.New("MCP stdio failed")

// AssembleMCP shares the management transport with CLI while keeping stdio owned by the MCP implementation.
func AssembleMCP(ctx context.Context, serve ServeStdio, spec io.Reader, connection rest.Options, toolsets []string) error {
	origin, err := rest.Origin(connection.Server)
	if err != nil || !strings.HasPrefix(origin, "https://") || serve == nil || spec == nil {
		return errMCP
	}
	if err := connection.Credential.Reveal(func(token []byte) error {
		if len(token) <= len("cdn_ai_") || string(token[:len("cdn_ai_")]) != "cdn_ai_" {
			return errCredential
		}
		return nil
	}); err != nil {
		return errCredential
	}
	connection.Accept = "application/json"
	api, closeIdle, err := rest.New(connection)
	if err != nil {
		return err
	}
	defer closeIdle()
	if err := serve(ctx, spec, api, slices.Clone(toolsets)); err != nil && ctx.Err() == nil {
		return errMCP
	}
	return nil
}

func (options Options) mcp(ctx context.Context, args []string, store *contextStore, credentials credentialStore) int {
	switch {
	case len(args) == 0, slices.Equal(args, []string{"--help"}), slices.Equal(args, []string{"serve", "--help"}):
		_, _ = fmt.Fprintf(options.Stdout, "%s\n  --toolsets <list>          %s\n  --response-budget <bytes>  %s\n%s\n",
			options.text("help.mcp-usage"), options.text("help.mcp-toolsets"), options.text("help.mcp-response-budget"), options.text("help.mcp-env"))
		return 0
	case args[0] != "serve":
		return options.fail(2, "bootstrap.mcp-args")
	}
	flags := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	sets := flags.String("toolsets", strings.Join(options.MCPToolsets, ","), options.text("help.mcp-toolsets"))
	budget := flags.Int("response-budget", 16<<10, options.text("help.mcp-response-budget"))
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *budget < 1 || *budget > mcp.MaxTextBudget {
		return options.fail(2, "bootstrap.mcp-args")
	}
	var toolsets []string
	if *sets != "" {
		toolsets = strings.Split(*sets, ",")
	}
	saved, err := selectContext(ctx, store, options.Getenv)
	if err != nil {
		return options.fail(2, "bootstrap.context")
	}
	server, err := options.mcpOrigin(saved.Server)
	if err != nil {
		return options.fail(2, "bootstrap.mcp-origin")
	}
	ca, err := store.ca(server, options.Getenv)
	if err != nil {
		return options.fail(9, "bootstrap.ca")
	}
	credential, err := options.mcpCredential(ctx, store.selected, credentials)
	if err != nil {
		return options.fail(3, "bootstrap.mcp-credential")
	}
	defer credential.Destroy()
	serve, spec := options.MCP, options.MCPSpec
	if serve == nil {
		serve = func(ctx context.Context, spec io.Reader, api *rest.Client, toolsets []string) error {
			return mcp.ServeStdioWithBudget(ctx, spec, api, toolsets, *budget)
		}
	}
	if spec == nil {
		spec, err = openapi.JSON()
		if err != nil {
			return options.fail(9, "bootstrap.mcp-spec")
		}
	}
	err = AssembleMCP(ctx, serve, spec, rest.Options{
		Server: server, CAPEM: ca, Credential: credential,
	}, toolsets)
	if errors.Is(err, errCredential) || errors.Is(err, rest.ErrCredential) {
		return options.fail(3, "bootstrap.mcp-credential")
	}
	if err != nil {
		return options.fail(9, "bootstrap.mcp-start")
	}
	return 0
}

func (options Options) mcpOrigin(saved string) (string, error) {
	server := options.Getenv("CODENAME_SERVER")
	if server == "" {
		server = saved
	}
	origin, err := rest.Origin(server)
	if err != nil || !strings.HasPrefix(origin, "https://") || saved != "" && origin != saved {
		return "", rest.ErrOrigin
	}
	return origin, nil
}

func (options Options) mcpCredential(ctx context.Context, selected contextEntry, credentials credentialStore) (secretvalue.Value, error) {
	token := options.Getenv(tokenEnv)
	org := options.Getenv("CODENAME_ORG")
	if org != "" && selected.scopeOrganization() != "" && !strings.EqualFold(org, selected.scopeOrganization()) {
		return secretvalue.Value{}, errCredential
	}
	if token == "" {
		return credentials.load(ctx, selected)
	}
	data := []byte(token)
	defer clear(data)
	return secretvalue.New(data), nil
}

func (options Options) attachTerminal(wiring *cli.Options) {
	input, inTTY := options.Stdin.(*os.File)
	output, outTTY := options.Stdout.(*os.File)
	if !inTTY || !outTTY || !term.IsTerminal(int(input.Fd())) || !term.IsTerminal(int(output.Fd())) {
		return
	}
	wiring.CanPrompt = true
	wiring.ReadSecret = func(ctx context.Context, prompt string) ([]byte, error) {
		if runtime.GOOS == "linux" {
			return promptSecret(ctx, prompt)
		}
		_, _ = fmt.Fprint(options.Stderr, prompt+" > ")
		value, err := term.ReadPassword(int(input.Fd()))
		_, _ = fmt.Fprintln(options.Stderr)
		return value, err
	}
	wiring.ReadConfirmation = func(prompt string) (string, error) {
		_, _ = fmt.Fprint(options.Stderr, prompt+" > ")
		value, err := bufio.NewReaderSize(input, 1024).ReadSlice('\n')
		return strings.TrimSuffix(strings.TrimSuffix(string(value), "\n"), "\r"), err
	}
}

// Linux setup must remove the temporary authenticator URI on interruption
// or expiry, including while waiting for a code. Keep the descriptor
// pollable and read Ctrl+C in the same no-echo input loop as the secret.
func promptSecret(ctx context.Context, prompt string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR|readFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tty.Close() }()
	fd := int(tty.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer func() { _ = term.Restore(fd, state) }()
	stop := context.AfterFunc(ctx, func() { _ = tty.SetReadDeadline(time.Now()) })
	defer stop()
	value, err := term.NewTerminal(tty, "").ReadPassword(prompt + " > ")
	if err != nil || ctx.Err() != nil {
		_, _ = fmt.Fprint(tty, "\r\n")
		return nil, errors.Join(err, ctx.Err())
	}
	return []byte(value), nil
}

func (options Options) actionTOTPPrompt(ctx context.Context) (string, error) {
	// This fixed message is shared by all management step-up actions.
	return options.readTOTP(ctx, "auth.mfa-prompt")
}
