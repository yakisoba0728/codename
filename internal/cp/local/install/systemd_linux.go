package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/deploy/roles"
	"github.com/codename-dev/codename/internal/cp/local/roleexec"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/validate"
)

const (
	userFile = "sysusers.d/codename.conf"
	tmpFile  = "tmpfiles.d/codename.conf"
)

var services = []string{"signer", "worker", "gateway", "api"}

func unit(role string) string { return "codename-server@" + role + ".service" }

func systemFiles() map[string]string {
	files := map[string]string{
		userFile:                     "codename.conf",
		tmpFile:                      "codename-tmpfiles.conf",
		"systemd/system/" + unit(""): unit(""),
	}
	for _, role := range services {
		name := unit(role) + ".d/sockets.conf"
		files["systemd/system/"+name] = name
	}
	return files
}

func missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

func verifySystemFile(path string, data []byte) error {
	parent := filepath.Dir(path)
	for missing(parent) {
		parent = filepath.Dir(parent)
	}
	if !execargv.TrustedDirectory(parent) {
		return fmt.Errorf("check parent directory ownership and permissions for %s", path)
	}
	if missing(path) {
		return nil
	}
	info, err := os.Lstat(path)
	if err == nil && info.Mode() == 0o644 && validate.OwnerIs(info, int64(os.Geteuid())) && info.Size() == int64(len(data)) {
		file, err := os.OpenRoot(filepath.Dir(path))
		if err == nil {
			defer func() { _ = file.Close() }()
			existing, err := file.ReadFile(filepath.Base(path))
			if err == nil && bytes.Equal(existing, data) {
				return nil
			}
		}
	}
	return fmt.Errorf("existing %s differs from this release, no overwrite", path)
}

func checkUnits(etc string) error {
	for target, source := range systemFiles() {
		data, err := roles.ReadFile(source)
		if err != nil {
			return err
		}
		if err := verifySystemFile(filepath.Join(etc, target), data); err != nil {
			return err
		}
	}
	return checkOverrides(filepath.Join(etc, "systemd/system"))
}

func checkOverrides(base string) error {
	wants := filepath.Join(base, "multi-user.target.wants")
	if !missing(wants) && !execargv.TrustedDirectory(wants) {
		return errors.New("check multi-user.target.wants directory ownership")
	}
	for _, role := range append([]string{""}, services...) {
		path := filepath.Join(base, unit(role))
		if role != "" && !missing(path) {
			return fmt.Errorf("existing systemd instance %s would override the template", path)
		}
		if err := checkDropIns(path+".d", role != ""); err != nil {
			return err
		}
	}
	return nil
}

func checkDropIns(dir string, allowSockets bool) error {
	if !missing(dir) && !execargv.TrustedDirectory(dir) {
		return fmt.Errorf("check systemd drop-in directory ownership and permissions for %s", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		// A crash during publication can leave a regular staging file.
		// systemd only reads *.conf drop-ins.
		if strings.HasPrefix(entry.Name(), ".codename-") && !strings.HasSuffix(entry.Name(), ".conf") && entry.Type().IsRegular() {
			continue
		}
		if !allowSockets || entry.Name() != "sockets.conf" {
			return fmt.Errorf("check existing overrides in %s", dir)
		}
	}
	return nil
}

// Once the running phase is recorded we only diagnose missing configuration.
// Earlier phases can still publish files left absent by an interrupted start.
func CheckInstalled(ctx context.Context) error {
	if err := requireSystemFiles("/etc"); err != nil {
		return err
	}
	if err := checkLoadedUnits(ctx); err != nil {
		return err
	}
	return checkBootEnabled(ctx)
}

func checkBootEnabled(ctx context.Context) error {
	for _, role := range services {
		if state, err := execute(ctx, systemctl, "is-enabled", unit(role)); err != nil || state != "enabled" {
			return fmt.Errorf("check systemctl is-enabled %s, expected persistent boot enablement", unit(role))
		}
	}
	return nil
}

func requireSystemFiles(etc string) error {
	for target := range systemFiles() {
		path := filepath.Join(etc, target)
		if missing(path) {
			return fmt.Errorf("restore the installed file %s", path)
		}
	}
	return nil
}

// A unit in another systemd search directory can shadow the installed
// template even when every file under /etc matches the release.
func checkLoadedUnits(ctx context.Context) error {
	for _, role := range services {
		out, err := execute(ctx, systemctl, "show", "--property=LoadState,FragmentPath,DropInPaths,NeedDaemonReload,User,Group", unit(role))
		if err != nil || !matchesUnit(role, out) {
			return fmt.Errorf("check systemctl cat %s and daemon-reload, expected the installed template and role drop-in", unit(role))
		}
	}
	return nil
}

func matchesUnit(role, out string) bool {
	values := make(map[string]string)
	for line := range strings.Lines(out) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			values[key] = value
		}
	}
	const base = "/etc/systemd/system/"
	name := "codename-" + role
	return values["LoadState"] == "loaded" && values["NeedDaemonReload"] == "no" &&
		values["FragmentPath"] == base+unit("") && values["DropInPaths"] == base+unit(role)+".d/sockets.conf" &&
		values["User"] == name && values["Group"] == name
}

// publishSystemFile only installs absent files. The installer never truncates a
// live unit and cannot replace a file created between the check and publication.
func publishSystemFile(etc, target, source string) error {
	data, err := roles.ReadFile(source)
	if err != nil {
		return err
	}
	path := filepath.Join(etc, target)
	if err := verifySystemFile(path, data); err != nil || !missing(path) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".codename-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	_, err = temp.Write(data)
	if err := errors.Join(err, temp.Chmod(0o644), temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), path); err != nil {
		return err
	}
	if err := os.Remove(temp.Name()); err != nil {
		return err
	}
	// Persist the directory entry before the installation can advance to
	// a phase that requires this file to exist on the next boot.
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(parent.Sync(), parent.Close())
}

type UIDs map[string]uint32

// Only a matching sysusers file from an interrupted run permits the service
// accounts to exist before the configuration has been published.
func checkAccountNames() error {
	if !missing("/etc/" + userFile) {
		return nil
	}
	data, err := roles.ReadFile("codename.conf")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || (fields[0] != "g" && fields[0] != "u") {
			continue
		}
		name := fields[1]
		if _, err := user.LookupGroup(name); !errors.As(err, new(user.UnknownGroupError)) {
			return fmt.Errorf("group %s already exists or lookup failed, use a clean installation host", name)
		}
		if fields[0] == "u" {
			if _, err := user.Lookup(name); !errors.As(err, new(user.UnknownUserError)) {
				return fmt.Errorf("account %s already exists or lookup failed, use a clean installation host", name)
			}
		}
	}
	return nil
}

func LookupRoles() (UIDs, error) {
	ids := make(UIDs)
	seen := map[uint32]bool{}
	for _, role := range services {
		name := "codename-" + role
		account, err := user.Lookup(name)
		if err != nil {
			return nil, fmt.Errorf("check systemd-sysusers account %s", name)
		}
		group, err := user.LookupGroup(name)
		n, parseErr := strconv.ParseUint(account.Uid, 10, 32)
		if err != nil || group.Gid == "0" || group.Gid != account.Gid || parseErr != nil || n == 0 || n >= 1<<32-1 || seen[uint32(n)] {
			return nil, fmt.Errorf("check distinct non-root UID and primary group of %s", name)
		}
		ids[role] = uint32(n)
		seen[uint32(n)] = true
	}
	return ids, nil
}

func CreateAccounts(ctx context.Context) (UIDs, error) {
	if err := publishSystemFile("/etc", userFile, systemFiles()[userFile]); err != nil {
		return nil, err
	}
	if _, err := execute(ctx, sysusers, "/etc/"+userFile); err != nil {
		return nil, errors.New("systemd-sysusers failed, check /etc/" + userFile)
	}
	return LookupRoles()
}

func Start(ctx context.Context, endpoints Listeners, output io.Writer) error {
	for target, source := range systemFiles() {
		if err := publishSystemFile("/etc", target, source); err != nil {
			return err
		}
	}
	// Never let tmpfiles change an existing /etc/codename during a retry.
	if _, err := execute(ctx, tmpfiles, "--create", "--prefix=/run/codename", "/etc/"+tmpFile); err != nil {
		return errors.New("systemd-tmpfiles failed, check /etc/" + tmpFile)
	}
	if _, err := execute(ctx, systemctl, "daemon-reload"); err != nil {
		return errors.New("systemctl daemon-reload failed")
	}
	if err := checkLoadedUnits(ctx); err != nil {
		return err
	}
	for _, role := range services {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, _ = fmt.Fprintln(output, "enable and start", unit(role))
		if _, err := execute(ctx, systemctl, "enable", "--now", unit(role)); err != nil {
			return fmt.Errorf("check systemctl status %s before retrying", unit(role))
		}
	}
	if err := checkBootEnabled(ctx); err != nil {
		return err
	}
	return WaitReady(ctx, endpoints)
}

func WaitReady(ctx context.Context, endpoints Listeners) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		problem := readiness(ctx, endpoints)
		if problem == "" {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("not ready: %s; check systemctl status and journalctl for the role", problem)
		case <-ticker.C:
		}
	}
}

func readiness(ctx context.Context, endpoints Listeners) string {
	pids := make(map[string]string)
	for _, role := range services {
		if _, err := execute(ctx, systemctl, "is-active", "--quiet", unit(role)); err != nil {
			return unit(role)
		}
		pids[role] = mainPID(ctx, role)
		if pids[role] == "" {
			return unit(role) + " MainPID"
		}
	}
	for address, role := range endpoints.byRole() {
		if !managedListener(ctx, address, pids[role]) {
			return role + " " + address
		}
	}
	list, err := execute(ctx, sockets, "-Hlxnp")
	if err != nil {
		return "ss -Hlxnp"
	}
	for _, socket := range []struct{ role, name string }{
		{"signer", "sign/work.sock"}, {"signer", "sign/edge.sock"}, {"signer", "transition/review.sock"}, {"signer", "session/agent.sock"},
		{"worker", "registry-inspection/worker.sock"}, {"worker", "log-intake/worker.sock"},
		{"gateway", "edge-relay/work.sock"},
		{"api", "bootstrap/local.sock"}, {"api", "enrollment-lookup/lookup.sock"}, {"api", "supply/intake.sock"},
		{"api", "supply/route.sock"}, {"api", "provider-material/accept.sock"},
	} {
		path := "/run/codename/" + socket.name
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSocket == 0 || !ownsSocket(list, path, pids[socket.role]) {
			return unit(socket.role) + " " + path
		}
	}
	ids, err := LookupRoles()
	if err != nil {
		return "role UIDs"
	}
	if _, err := roleexec.Run(ctx, int(ids["api"]), []string{"status", "--socket", "/run/codename/bootstrap/local.sock"}); err != nil {
		return "API bootstrap status"
	}
	return ""
}
