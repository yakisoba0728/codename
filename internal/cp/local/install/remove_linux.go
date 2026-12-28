package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/validate"
)

// Record ownership before enabling the first instance. Existing templates
// or enablement links may belong to a manually administered installation.
func FreshServiceInstall() bool { return freshServiceInstall("/etc/systemd/system") }

func freshServiceInstall(base string) bool {
	if !missing(filepath.Join(base, unit(""))) {
		return false
	}
	for _, role := range services {
		if !missing(filepath.Join(base, unit(role)+".d", "sockets.conf")) ||
			!missing(filepath.Join(base, "multi-user.target.wants", unit(role))) {
			return false
		}
	}
	return true
}

// Only the exact multi-user.target links created by this release are removable.
// Never ask systemctl disable to follow and remove other administrator aliases.
func serviceLink(base, role string, remove bool) error {
	if !slices.Contains(services, role) {
		return errors.New("unknown control-plane service")
	}
	wants := filepath.Join(base, "multi-user.target.wants")
	if missing(wants) && execargv.TrustedDirectory(base) {
		return nil
	}
	if !execargv.TrustedDirectory(wants) {
		return errors.New("check multi-user.target.wants directory ownership")
	}
	root, err := os.OpenRoot(wants)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := unit(role)
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || info.Mode()&os.ModeSymlink == 0 || !validate.OwnerIs(info, int64(os.Geteuid())) {
		return fmt.Errorf("unexpected boot entry for %s", name)
	}
	to, err := root.Readlink(name)
	if err != nil {
		return err
	}
	// Cleaning a link containing "dir/.." can change its meaning when dir
	// is itself a symlink. Only accept the two forms systemd creates.
	if to != "../"+unit("") && to != filepath.Join(base, unit("")) {
		return fmt.Errorf("unexpected boot link for %s", name)
	}
	if !remove {
		return nil
	}
	same, err := root.Lstat(name)
	if err != nil || !os.SameFile(info, same) {
		return errors.New("boot link changed during removal")
	}
	if err := root.Remove(name); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func CheckServiceRemoval(ctx context.Context) error {
	if err := requireSystemFiles("/etc"); err != nil {
		return err
	}
	if err := checkUnits("/etc"); err != nil {
		return err
	}
	if err := checkLoadedUnits(ctx); err != nil {
		return err
	}
	for _, role := range services {
		if err := serviceLink("/etc/systemd/system", role, false); err != nil {
			return err
		}
	}
	return nil
}

// Stop after the installation record has been durably marked as stopping.
// Repeating either stop or the removal of a missing enablement link is safe.
func RemoveServices(ctx context.Context, output io.Writer) error {
	if err := CheckServiceRemoval(ctx); err != nil {
		return err
	}
	for _, role := range slices.Backward(services) {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(output, "stop", unit(role))
		if _, err := execute(ctx, systemctl, "stop", unit(role)); err != nil {
			return fmt.Errorf("cannot stop %s", unit(role))
		}
	}
	for _, role := range services {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := serviceLink("/etc/systemd/system", role, true); err != nil {
			return err
		}
	}
	if _, err := execute(ctx, systemctl, "daemon-reload"); err != nil {
		return errors.New("systemctl daemon-reload failed")
	}
	return CheckServicesStopped(ctx)
}

func CheckServicesStopped(ctx context.Context) error {
	for _, role := range services {
		state, err := execute(ctx, systemctl, "show", "--property=ActiveState", "--value", unit(role))
		if err != nil || state != "inactive" {
			return fmt.Errorf("verify that %s is inactive", unit(role))
		}
		enabled, err := execute(ctx, systemctl, "show", "--property=UnitFileState", "--value", unit(role))
		if err != nil || enabled != "disabled" {
			return fmt.Errorf("check manually configured boot links for %s", unit(role))
		}
	}
	return nil
}
