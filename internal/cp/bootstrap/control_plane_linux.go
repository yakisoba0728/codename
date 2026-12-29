package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	local "github.com/codename-dev/codename/internal/cp/local/install"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const controlPlaneUsage = "usage: codename-server install control-plane plan|preflight|apply --installation UUID --database-admin-dsn-file PATH [--isolation standard|evaluation] [--gateway-ip IPv4] [--goose PATH]"

type planeOptions struct {
	ID                                     work.ID
	Isolation, GatewayIP, AdminFile, Goose string
}

func (o planeOptions) listeners() local.Listeners {
	return local.Listeners{Management: "127.0.0.1:7400", Gateway: o.GatewayIP + ":7443", Enrollment: o.GatewayIP + ":7444"}
}

func parsePlaneOptions(args []string) (planeOptions, error) {
	var o planeOptions
	flags := flag.NewFlagSet("install control-plane", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	installation := flags.String("installation", "", "")
	flags.StringVar(&o.AdminFile, "database-admin-dsn-file", "", "")
	flags.StringVar(&o.Goose, "goose", "/usr/local/libexec/codename/goose", "")
	flags.StringVar(&o.Isolation, "isolation", "standard", "")
	flags.StringVar(&o.GatewayIP, "gateway-ip", "127.0.0.1", "")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return o, flag.ErrHelp
	} else if err != nil || flags.NArg() != 0 {
		return o, errUsage
	}
	var err error
	if o.ID, err = work.ParseID(*installation); err != nil || o.ID == (work.ID{}) {
		return o, errors.New("specify a nonzero lowercase installation UUID")
	}
	for _, path := range []string{o.AdminFile, o.Goose} {
		if !setupPath(path) || validate.Text(path, 4096) != nil || path == keyFileDirectory || strings.HasPrefix(path, keyFileDirectory+"/") {
			return o, errors.New("use absolute input paths outside /etc/codename")
		}
	}
	if o.Isolation != "standard" && o.Isolation != "evaluation" {
		return o, errors.New("choose standard or evaluation isolation")
	}
	if ip, err := netip.ParseAddr(o.GatewayIP); err != nil || !ip.Is4() || (!ip.IsLoopback() && !ip.IsPrivate()) {
		return o, errors.New("gateway-ip must be a local loopback or private IPv4 address")
	}
	return o, nil
}

func runControlPlane(ctx context.Context, args []string, stdout, output io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprintln(stdout, controlPlaneUsage)
		return 0
	}
	if len(args) == 0 || (args[0] != "plan" && args[0] != "preflight" && args[0] != "apply") {
		_, _ = fmt.Fprintln(output, controlPlaneUsage)
		return 2
	}
	opts, err := parsePlaneOptions(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(stdout, controlPlaneUsage)
		return 0
	}
	if err != nil {
		if !errors.Is(err, errUsage) {
			_, _ = fmt.Fprintln(output, err)
		}
		_, _ = fmt.Fprintln(output, controlPlaneUsage)
		return 2
	}
	if args[0] == "plan" {
		listeners := opts.listeners()
		_, _ = fmt.Fprintf(stdout, `Offline plan for %s (%s, local management)
1. Check Ubuntu 24.04 amd64, systemd, server, goose, memory, space, ports and dedicated PostgreSQL 18.
2. Install /etc/sysusers.d/codename.conf and create separate api, gateway, worker and signer accounts.
3. Publish /etc/codename with peers.env, api/environment, worker/environment, signer/environment, worker/server.json, signer/server.json, gateway/server.json, TLS and storage keys.
4. Prepare /etc/codename/db/initial and migrate the database using %s.
5. Initialize https://%s and write /etc/codename/setup-token and /etc/codename/recovery-master.age.
6. Install /etc/tmpfiles.d/codename.conf and /etc/systemd/system/codename-server@.service with drop-ins.
7. Enable signer, worker, gateway and api, verify IPC and listeners %s, %s, %s.
Completed steps are preserved. Run preflight to check this host.
`, opts.ID, opts.Isolation, opts.Goose, listeners.Management, listeners.Management, listeners.Gateway, listeners.Enrollment)
		return 0
	}
	if !localRoot() {
		_, _ = fmt.Fprintln(output, "run preflight or apply as root on the installation host")
		return 2
	}
	if err := installPlane(ctx, opts, args[0] == "apply", output); err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 1
	}
	if args[0] == "preflight" {
		_, _ = fmt.Fprintln(stdout, "control-plane preflight passed")
		return 0
	}
	_, _ = fmt.Fprintln(stdout, "https://"+opts.listeners().Management, "/etc/codename/management-ca.pem")
	for _, path := range []string{"/etc/codename/setup-token", "/etc/codename/" + planeKit} {
		if !absent(path) {
			_, _ = fmt.Fprintln(stdout, path)
		}
	}
	_, _ = fmt.Fprintln(stdout, "sudo -u codename-api /usr/local/bin/codename-server status --socket /run/codename/bootstrap/local.sock")
	return 0
}

func readPlaneForID(dir string, id work.ID) (planeState, error) {
	var recorded planeState
	body, err := readSecretKeyFile(filepath.Join(dir, planeRecord), os.Geteuid(), 64<<10)
	if err != nil || json.Unmarshal(body, &recorded, json.RejectUnknownMembers(true)) != nil || recorded.Options.ID != id {
		return planeState{}, errors.New("installation record missing or UUID does not match")
	}
	return readPlaneState(dir, recorded.Options)
}

func readPlaneState(dir string, opts planeOptions) (planeState, error) {
	if absent(dir) {
		return planeState{Options: opts}, nil
	}
	var s planeState
	info, err := os.Lstat(dir)
	if err != nil || info.Mode() != os.ModeDir|0o755 || !validate.OwnedByRootOrUser(info) {
		return s, fmt.Errorf("check existing configuration directory %s, expected root-owned 0755", dir)
	}
	body, err := readSecretKeyFile(filepath.Join(dir, planeRecord), os.Geteuid(), 64<<10)
	if err != nil || json.Unmarshal(body, &s, json.RejectUnknownMembers(true)) != nil || s.Options != opts ||
		!s.databaseConfig(dir).valid() || len(s.Files) == 0 || s.Expires.IsZero() {
		return s, fmt.Errorf("existing %s is unmanaged or has different installation options, refusing to replace it", dir)
	}
	switch s.Phase {
	case "configured", "database", "setup", "running", "stopping", "stopped":
	default:
		return s, errors.New("unknown control-plane installation phase")
	}
	return s, nil
}

func (s planeState) verify(dir string) error {
	ids, err := local.LookupRoles()
	if err != nil || !maps.Equal(ids, s.UIDs) {
		return errors.New("restore the original service accounts and UIDs")
	}
	if !s.Expires.After(time.Now()) {
		return errors.New("initial certificates or signing key expired, renew them before starting services")
	}
	for _, name := range []string{"db", "db/initial"} {
		path := filepath.Join(dir, name)
		if name == "db/initial" && s.Phase == "configured" && absent(path) {
			continue
		}
		if info, err := os.Lstat(path); err != nil || !validate.OwnedByRoot(info) || info.Mode() != os.ModeDir|0o755 {
			return fmt.Errorf("check the original credential directory %s", path)
		}
	}
	if err := s.verifyFiles(dir); err != nil {
		return err
	}
	if err := secretKeyFilesIn(dir, int(ids["api"]), int(ids["worker"])).Check(); err != nil {
		return errors.New("restore the original storage master, key list and recipients")
	}
	return nil
}

func installPlane(ctx context.Context, opts planeOptions, apply bool, output io.Writer) error {
	const dir = keyFileDirectory
	state, err := readPlaneState(dir, opts)
	if err != nil {
		return err
	}
	if state.Phase == "stopping" {
		return errors.New("finish uninstall control-plane apply before restarting this installation")
	}
	if state.Phase != "" {
		if err := state.verify(dir); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(output, "preserving existing installation at phase", state.Phase)
	}
	if err := local.Preflight(ctx, opts.Isolation, opts.listeners(), state.Phase == "setup" || state.Phase == "running" || state.Phase == "stopped", output); err != nil {
		return err
	}
	if state.Phase == "running" {
		if err := local.CheckInstalled(ctx); err != nil || !apply {
			return err
		}
		return local.WaitReady(ctx, opts.listeners())
	}
	server, err := state.preflightDatabase(ctx, dir)
	if err != nil || !apply {
		return err
	}
	unlock, err := update.Lock("/run/codename-install")
	if err != nil {
		return errors.New("check /run/codename-install and wait for any other installation to finish")
	}
	defer unlock()
	current, err := readPlaneState(dir, opts)
	if err != nil || state.Phase != current.Phase {
		return errors.New("installation changed during checks, retry with the original options")
	}
	return current.advance(ctx, dir, systemPlaneSteps(dir, opts, server, output), output)
}

func (s *planeState) preflightDatabase(ctx context.Context, dir string) (*url.URL, error) {
	if s.Phase != "" && s.Phase != "configured" {
		return nil, nil
	}
	if err := local.CheckGoose(ctx, s.Options.Goose); err != nil {
		return nil, err
	}
	server, err := readPlaneDSN(s.Options.AdminFile)
	if err != nil {
		return nil, err
	}
	return server, s.checkTarget(ctx, dir, server)
}

func systemPlaneSteps(dir string, opts planeOptions, server *url.URL, output io.Writer) planeSteps {
	return planeSteps{
		configure: func(ctx context.Context, s *planeState) error {
			ids, err := local.CreateAccounts(ctx)
			if err != nil {
				return err
			}
			s.UIDs = ids
			return s.stage(dir, time.Now())
		},
		database: func(ctx context.Context, s *planeState) error {
			// Use the exact URL checked above even if the input file changed.
			_, err := prepareInstallDatabase(ctx, s.databaseConfig(dir), server, opts.Goose, opts.ID, output)
			if err != nil {
				return fmt.Errorf("database preparation failed, check PostgreSQL and goose, then retry: %w", err)
			}
			return s.recordCredentials(dir)
		},
		setup: func(ctx context.Context, s *planeState) error { return s.initialize(ctx, dir) },
		start: func(ctx context.Context, s *planeState) error {
			if !s.ManagedBoot && s.Phase == "setup" && local.FreshServiceInstall() {
				s.ManagedBoot = true
				if err := s.save(dir); err != nil {
					return err
				}
			}
			return local.Start(ctx, opts.listeners(), output)
		},
	}
}

type planeSteps struct {
	configure, database, setup, start func(context.Context, *planeState) error
}

// The configuration directory is published together with the first record.
// Every later step is retryable if interrupted before its record reaches disk.
func (s *planeState) advance(ctx context.Context, dir string, steps planeSteps, output io.Writer) error {
	for s.Phase != "running" {
		if err := ctx.Err(); err != nil {
			return err
		}
		var run func(context.Context, *planeState) error
		var next string
		switch s.Phase {
		case "":
			run, next = steps.configure, "configured"
		case "configured":
			run, next = steps.database, "database"
		case "database":
			run, next = steps.setup, "setup"
		case "setup", "stopped":
			run, next = steps.start, "running"
		default:
			return errors.New("unknown installation phase")
		}
		_, _ = fmt.Fprintln(output, "preparing installation phase", next)
		if err := run(ctx, s); err != nil {
			return fmt.Errorf("stopped before %s, rerun with the same options: %w", next, err)
		}
		s.Phase = next
		if next != "configured" {
			if err := s.save(dir); err != nil {
				return fmt.Errorf("could not record phase %s, check free disk space and retry", next)
			}
		}
	}
	return nil
}

func (s *planeState) checkTarget(ctx context.Context, dir string, server *url.URL) error {
	target := *server
	target.User = nil
	binding := sha256.Sum256([]byte(target.String()))
	if s.Phase != "" && s.Target != binding {
		return errors.New("database target changed, restore the original DSN file")
	}
	s.Target = binding
	var logins []postgres.LoginReplacement
	initial := filepath.Join(dir, "db/initial")
	if !absent(initial) {
		var err error
		logins, _, err = loadInitialDatabaseFiles(s.databaseConfig(dir), server, initial)
		if err != nil {
			return errors.New("existing database credentials do not match, restore the original db/initial files")
		}
	}
	if err := postgres.CheckInstallTarget(ctx, server.String(), logins); err != nil {
		return fmt.Errorf("check the dedicated PostgreSQL 18 database, clock and provisioning privileges: %w", err)
	}
	return nil
}

func readPlaneDSN(path string) (*url.URL, error) {
	dir, err := openSigningDirectory(filepath.Dir(path))
	if err != nil {
		return nil, errors.New("use a root-owned directory without symlinks for --database-admin-dsn-file")
	}
	_ = dir.Close()
	body, err := readSecretKeyFile(path, 0, 8192)
	if err != nil {
		return nil, errors.New("provide a root-owned 0400 PostgreSQL URL file with --database-admin-dsn-file")
	}
	defer clear(body)
	return parsePlaneDSN(strings.TrimSpace(string(body)))
}

func parsePlaneDSN(value string) (*url.URL, error) {
	server, err := url.Parse(value)
	if err != nil || (server.Scheme != "postgres" && server.Scheme != "postgresql") || server.User.Username() == "" ||
		server.Hostname() == "" || strings.ContainsAny(server.Host, ",%") || server.Fragment != "" || len(server.Path) < 2 || strings.Contains(server.Path[1:], "/") {
		return nil, errors.New("use a single-host PostgreSQL URL including user and database")
	}
	values, err := url.ParseQuery(server.RawQuery)
	if err != nil {
		return nil, errInstallDatabaseConfig
	}
	for key, entries := range values {
		if len(entries) != 1 || (key != "sslmode" && key != "sslrootcert" && key != "connect_timeout") {
			return nil, errors.New("only sslmode, sslrootcert and connect_timeout are supported in the installation URL")
		}
	}
	ip, _ := netip.ParseAddr(server.Hostname())
	mode := values.Get("sslmode")
	if mode != "verify-full" && (mode != "disable" || !ip.IsLoopback()) {
		return nil, errors.New("specify sslmode=verify-full, or sslmode=disable for a literal loopback address")
	}
	if values.Has("sslrootcert") {
		if err := checkPlaneCA(values.Get("sslrootcert")); err != nil {
			return nil, err
		}
	}
	return server, nil
}

// The admin and migrator connect outside the service mount namespace.
// Reject hidden paths before the database phase commits the connection URLs.
func checkPlaneCA(ca string) error {
	if !setupPath(ca) || validate.Text(ca, 4096) != nil {
		return errors.New("use an absolute sslrootcert file path readable by all service accounts")
	}
	for _, hidden := range []string{"/root", "/home", "/run/user", "/tmp", "/var/tmp"} {
		if ca == hidden || strings.HasPrefix(ca, hidden+"/") {
			return errors.New("ProtectHome and PrivateTmp hide this sslrootcert path from services, use a shared CA file under /etc")
		}
	}
	return nil
}

func (s *planeState) recordCredentials(dir string) error {
	roles := s.databaseConfig(dir).Roles
	for role, entry := range roles {
		names := []string{role + ".dsn"}
		if role == "backup" {
			names = append(names, "backup.passfile")
		}
		for _, name := range names {
			digest, err := readPlaneDigest(filepath.Join(dir, "db/initial", name), 0o600, entry.UID)
			if err != nil {
				return fmt.Errorf("check the %s installation credential", role)
			}
			s.Files["db/initial/"+name] = digest
		}
	}
	return nil
}

func (s planeState) initialize(ctx context.Context, dir string) error {
	cfg := initialSetup{
		retryInitial: true,
		dsnFile:      filepath.Join(dir, "db/initial/recovery.dsn"), identityFile: filepath.Join(dir, "identity.key"),
		token: filepath.Join(dir, "setup-token"), publicKeyFile: filepath.Join(dir, "work.pub"),
		installation: postgres.InitialInstallation{ID: s.Options.ID, Access: "local", Isolation: s.Options.Isolation,
			Origin: "https://" + s.Options.listeners().Management, WorkKeyID: workKeyID, WorkKeyExpiresAt: s.Expires},
	}
	// A token is published only after both database commits. A retry in the
	// narrow window before recording this step must not replace it.
	if !absent(cfg.token) {
		token, err := readSetupInput(cfg.token, 4096)
		defer clear(token)
		if err != nil || !strings.HasPrefix(string(token), "cdn_st_") {
			return errSetupFile
		}
		return nil
	}
	return cfg.run(ctx)
}
