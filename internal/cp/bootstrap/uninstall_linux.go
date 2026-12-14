package bootstrap

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"

	local "github.com/codename-dev/codename/internal/cp/local/install"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/work"
)

const planeUninstallUsage = "usage: codename-server uninstall control-plane plan|apply --installation UUID"

func runPlaneUninstall(ctx context.Context, args []string, stdout, output io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, _ = fmt.Fprintln(stdout, planeUninstallUsage)
		return 0
	}
	if len(args) != 4 || args[0] != "control-plane" || (args[1] != "plan" && args[1] != "apply") || args[2] != "--installation" {
		_, _ = fmt.Fprintln(output, planeUninstallUsage)
		return 2
	}
	id, err := work.ParseID(args[3])
	if err != nil || id == (work.ID{}) || !localRoot() {
		_, _ = fmt.Fprintln(output, "use the installed UUID and run as root on the installation host")
		return 2
	}
	if err := uninstallPlane(ctx, id, args[1] == "apply", stdout); err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 1
	}
	return 0
}

func installedForRemoval(dir string, id work.ID) (planeState, error) {
	var recorded planeState
	body, err := readSecretKeyFile(filepath.Join(dir, planeRecord), os.Geteuid(), 64<<10)
	if err != nil || json.Unmarshal(body, &recorded, json.RejectUnknownMembers(true)) != nil || recorded.Options.ID != id {
		return planeState{}, errors.New("installation record missing or UUID does not match")
	}
	state, err := readPlaneState(dir, recorded.Options)
	if err != nil {
		return planeState{}, err
	}
	if !state.ManagedBoot || (state.Phase != "running" && state.Phase != "stopping" && state.Phase != "stopped") {
		return planeState{}, errors.New("no verified service ownership record for this installation")
	}
	return state, nil
}

func uninstallPlane(ctx context.Context, id work.ID, apply bool, output io.Writer) error {
	const dir = keyFileDirectory
	if apply {
		unlock, err := update.Lock("/run/codename-install")
		if err != nil {
			return errors.New("another installation change is in progress")
		}
		defer unlock()
	}
	state, err := installedForRemoval(dir, id)
	if err != nil {
		return err
	}
	ids, err := local.LookupRoles()
	if err != nil || !maps.Equal(ids, state.UIDs) {
		return errors.New("service account ownership changed")
	}
	if err := state.verifyFiles(dir); err != nil {
		return err
	}
	if err := local.CheckServiceRemoval(ctx); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(output, "installation %s (%s)\nStop api, gateway, worker and signer and remove their boot links.\nKeep PostgreSQL, configuration, keys, accounts, unit files, binaries and application data.\n", id, state.Phase); err != nil {
		return err
	}
	if state.Phase == "stopped" {
		return local.CheckServicesStopped(ctx)
	}
	if !apply {
		return nil
	}
	return state.stopServices(ctx, dir, output, local.RemoveServices)
}

func (s *planeState) stopServices(ctx context.Context, dir string, out io.Writer, stop func(context.Context, io.Writer) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.ManagedBoot || (s.Phase != "running" && s.Phase != "stopping") {
		return errors.New("cannot remove unmanaged services")
	}
	if s.Phase == "running" {
		s.Phase = "stopping"
		if err := s.save(dir); err != nil {
			return err
		}
	}
	if err := stop(ctx, out); err != nil {
		return err
	}
	s.Phase = "stopped"
	return s.save(dir)
}
