// Package install handles the local operating system steps of a control-plane installation.
package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/execargv"
)

const (
	server    = "/usr/local/bin/codename-server"
	systemctl = "/usr/bin/systemctl"
	sysusers  = "/usr/bin/systemd-sysusers"
	tmpfiles  = "/usr/bin/systemd-tmpfiles"
	disk      = "/usr/bin/df"
	sockets   = "/usr/bin/ss"
)

// Listeners are the three TCP endpoints actually requested by the role files.
type Listeners struct {
	Management, Gateway, Enrollment string
}

func (l Listeners) byRole() map[string]string {
	return map[string]string{l.Management: "api", l.Gateway: "gateway", l.Enrollment: "gateway"}
}

func approve(path string, args []string) (execargv.ApprovedExecutable, error) {
	return execargv.Approve(execargv.Policy{
		Path: path, Directory: "/", Timeout: time.Minute, MaxOutput: 1 << 20, Env: []string{"LC_ALL=C"},
		AllowArgs: func(v []string) bool { return slices.Equal(v, args) },
	})
}

func execute(ctx context.Context, path string, args ...string) (string, error) {
	program, err := approve(path, args)
	if err != nil {
		return "", err
	}
	result, err := program.Run(ctx, nil, args...)
	return strings.TrimSpace(string(result.Stdout)), err
}

func checkProgram(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("install the executable at %s", path)
	}
	if _, err := approve(path, nil); err != nil {
		return fmt.Errorf("check the native program and root-owned parent directories of %s", path)
	}
	return nil
}

func supportedOS(release string) bool {
	var ubuntu, noble bool
	for line := range strings.Lines(release) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "ID":
			ubuntu = strings.Trim(value, `"`) == "ubuntu"
		case "VERSION_ID":
			noble = strings.Trim(value, `"`) == "24.04"
		}
	}
	return ubuntu && noble
}

func checkMemory(meminfo, isolation string) error {
	// Linux reserves part of the nominal RAM before reporting MemTotal.
	minimum := 900
	if isolation == "standard" {
		minimum *= 2
	}
	for line := range strings.Lines(meminfo) {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "MemTotal:" && fields[2] == "kB" {
			total, err := strconv.Atoi(fields[1])
			if err == nil && total >= minimum*1024 {
				return nil
			}
		}
	}
	return fmt.Errorf("%s requires at least %d MiB MemTotal, check /proc/meminfo", isolation, minimum)
}

func checkSpace(output string) error {
	_, values, _ := strings.Cut(output, "\n")
	fields := strings.Fields(values)
	if len(fields) == 2 {
		available, err := strconv.ParseUint(fields[0], 10, 64)
		inodes, inodeErr := strconv.ParseUint(fields[1], 10, 64)
		if err == nil && inodeErr == nil && available >= 64<<20 && inodes >= 512 {
			return nil
		}
	}
	return errors.New("check df, need 64 MiB and 512 free inodes")
}

func checkResources(ctx context.Context, isolation string) error {
	release, err := os.ReadFile("/etc/os-release")
	if err != nil || runtime.GOARCH != "amd64" || !supportedOS(string(release)) {
		return errors.New("use Ubuntu 24.04 LTS amd64 with systemd")
	}
	if info, err := os.Stat("/run/systemd/system"); err != nil || !info.IsDir() {
		return errors.New("boot the installation host with systemd")
	}
	mem, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return errors.New("mount /proc to check available memory")
	}
	if err := checkMemory(string(mem), isolation); err != nil {
		return err
	}
	for _, dir := range []string{"/etc", "/run", os.TempDir()} {
		out, err := execute(ctx, disk, "-B1", "--output=avail,iavail", "--", dir)
		if err != nil {
			return fmt.Errorf("cannot determine disk capacity for %s", dir)
		}
		if err := checkSpace(out); err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
	}
	return nil
}

func CheckGoose(ctx context.Context, goose string) error {
	if err := checkProgram(goose); err != nil {
		return err
	}
	if version, err := execute(ctx, goose, "-version"); err != nil || version != "goose version: v3.30.2" {
		return errors.New("install the pinned goose v3.30.2 executable from tools/versions.lock")
	}
	return nil
}

func checkInstalledServer() error {
	if err := checkProgram(server); err != nil {
		return err
	}
	installed, err := os.Stat(server)
	running, runErr := os.Stat("/proc/self/exe")
	if err != nil || runErr != nil || !os.SameFile(installed, running) || installed.Mode() != 0o755 {
		return errors.New("run the verified server installed at " + server + " with mode 0755")
	}
	return nil
}

// CheckInstalledConfiguration checks the binary and both on-disk and loaded
// service definitions without binding ports or starting any services.
func CheckInstalledConfiguration(ctx context.Context) error {
	if err := checkInstalledServer(); err != nil {
		return err
	}
	if err := checkUnits("/etc"); err != nil {
		return err
	}
	return CheckInstalled(ctx)
}

func Preflight(ctx context.Context, isolation string, endpoints Listeners, initialized bool, output io.Writer) error {
	if err := checkInstalledServer(); err != nil {
		return err
	}
	for _, path := range []string{systemctl, sysusers, tmpfiles, disk, sockets} {
		if err := checkProgram(path); err != nil {
			return err
		}
	}
	if err := checkResources(ctx, isolation); err != nil {
		return err
	}
	if isolation == "evaluation" {
		_, _ = fmt.Fprintln(output, "warning: evaluation is for one trusted team, image deployments only at 1 GiB")
	}
	if !initialized && !missing("/run/codename") {
		return errors.New("existing /run/codename, check for another installation")
	}
	if err := checkUnits("/etc"); err != nil {
		return err
	}
	if err := checkAccountNames(); err != nil {
		return err
	}
	for endpoint, role := range endpoints.byRole() {
		if err := checkPort(ctx, endpoint); err != nil {
			if !initialized || !managedListener(ctx, endpoint, mainPID(ctx, role)) {
				return fmt.Errorf("cannot bind %s for %s, check address and port ownership", endpoint, role)
			}
		}
	}
	return nil
}

func checkPort(ctx context.Context, address string) error {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", address)
	if err != nil {
		return err
	}
	return l.Close()
}

func mainPID(ctx context.Context, role string) string {
	pid, err := execute(ctx, systemctl, "show", "--property=MainPID", "--value", unit(role))
	n, parseErr := strconv.Atoi(pid)
	if err != nil || parseErr != nil || n < 2 {
		return ""
	}
	return pid
}

func managedListener(ctx context.Context, address, pid string) bool {
	_, port, err := net.SplitHostPort(address)
	if pid == "" || err != nil || port == "" {
		return false
	}
	out, err := execute(ctx, sockets, "-Hltnp4", "sport", "=", port)
	return err == nil && ownsAddress(out, address, pid)
}

// An abandoned Unix socket has the same file type and owner as a live one.
// Match the listening stream and the role's main process as well.
func ownsSocket(list, path, pid string) bool {
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[0] == "u_str" && fields[1] == "LISTEN" &&
			fields[4] == path && strings.Contains(line, "pid="+pid+",") {
			return true
		}
	}
	return false
}

func ownsAddress(list, address, pid string) bool {
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[0] == "LISTEN" && fields[3] == address && strings.Contains(line, "pid="+pid+",") {
			return true
		}
	}
	return false
}
