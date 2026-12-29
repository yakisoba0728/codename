package bootstrap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"

	local "github.com/codename-dev/codename/internal/cp/local/install"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const ociTrustUsage = "usage: codename-server install oci-trust --installation UUID --trust-file PATH --sha256 HEX [--apply] (dry-run by default)"

type ociTrustHost struct {
	dir, installLock, upgradeLock string
	lookupRoles                   func() (local.UIDs, error)
	checkServices                 func(context.Context) error
}

func runOCITrust(ctx context.Context, args []string, stdout, output io.Writer) int {
	host := ociTrustHost{keyFileDirectory, "/run/codename-install", upgradeState, local.LookupRoles, local.CheckInstalledConfiguration}
	return host.run(ctx, args, stdout, output)
}

func (h ociTrustHost) run(ctx context.Context, args []string, stdout, output io.Writer) int {
	flags := flag.NewFlagSet("install oci-trust", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	installation := flags.String("installation", "", "")
	path := flags.String("trust-file", "", "")
	digest := flags.String("sha256", "", "")
	apply := flags.Bool("apply", false, "")
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(stdout, ociTrustUsage)
		return 0
	}
	id, idErr := work.ParseID(*installation)
	sum, sumErr := hex.DecodeString(*digest)
	if err != nil || flags.NArg() != 0 || idErr != nil || id == (work.ID{}) ||
		sumErr != nil || len(sum) != sha256.Size || *digest != strings.ToLower(*digest) ||
		!setupPath(*path) || validate.Text(*path, 4096) != nil || strings.HasPrefix(*path, h.dir+"/") {
		_, _ = fmt.Fprintln(output, ociTrustUsage)
		return 2
	}
	if !localRoot() {
		_, _ = fmt.Fprintln(output, "run as root on the installation host")
		return 2
	}
	if err := h.register(ctx, id, *path, [sha256.Size]byte(sum), *apply, stdout); err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 1
	}
	return 0
}

func readOCIBindingInput(path string, digest [sha256.Size]byte) (ociTrustedKey, error) {
	raw, err := readSetupInput(path, ociTrustLimit)
	defer clear(raw)
	if err != nil {
		return ociTrustedKey{}, errors.New("use a root-owned 0600 trust file in a protected directory without symlinks")
	}
	if sha256.Sum256(raw) != digest {
		return ociTrustedKey{}, errors.New("trust file SHA-256 differs from the verified CI digest")
	}
	entry, err := parseOCIBinding(raw)
	if err != nil {
		return ociTrustedKey{}, errors.New("expected one public binding from codename artifact sign --trust-file")
	}
	return entry, nil
}

func (h ociTrustHost) register(ctx context.Context, id work.ID, path string, digest [sha256.Size]byte, apply bool, out io.Writer) error {
	entry, err := readOCIBindingInput(path, digest)
	if err != nil {
		return err
	}
	if apply {
		unlock, err := update.Lock(h.installLock)
		if err != nil {
			return errors.New("check the installation lock and wait for other installation changes")
		}
		defer unlock()
		if !absent(h.upgradeLock, filepath.Join(h.dir, "upgrade.json")) {
			release, err := update.Lock(h.upgradeLock)
			if err != nil {
				return errors.New("check the upgrade lock and wait for the upgrade to finish")
			}
			defer release()
		}
	}
	state, err := h.checkInstallation(ctx, id)
	if err != nil {
		return err
	}
	return state.addOCIKey(ctx, h.dir, entry, apply, out)
}

func (s planeState) addOCIKey(ctx context.Context, dir string, entry ociTrustedKey, apply bool, out io.Writer) error {
	keys, err := s.ociTrustPair(dir)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "installation %s\norganization %s registry %s generation %d\nEd25519 public key SHA-256 %x\n",
		s.Options.ID, entry.Organization, entry.Registry, entry.Generation, sha256.Sum256(entry.PublicKey)); err != nil {
		return err
	}
	status := "dry-run: would add binding for api and worker"
	switch existing := keys[entry.ociKeyBinding]; {
	case existing != nil && !bytes.Equal(existing, entry.PublicKey):
		return errors.New("this organization, registry and generation already trust a different key. Refusing replacement")
	case existing != nil:
		status = "unchanged: binding already installed for api and worker"
	case len(keys) >= ociKeyLimit:
		return errors.New("OCI trust limit reached (100 bindings)")
	case apply:
		if err := s.publishOCIBinding(ctx, dir, entry, publishSecretKeyFile); err != nil {
			return fmt.Errorf("publication incomplete, do not restart services. Check disk and retry with the same inputs: %w", err)
		}
		status = "added binding for api and worker"
	}
	// Repeating apply after a failed directory sync must also retry the sync,
	// even if the first rename is already visible.
	if apply {
		if err := errors.Join(syncCredentialDirectory(filepath.Join(dir, ociTrustDir)), syncCredentialDirectory(dir)); err != nil {
			return errors.New("cannot confirm durable OCI trust files. Check disk and repeat --apply before restarting")
		}
	}
	if _, err := fmt.Fprintln(out, status); err != nil {
		return err
	}
	if apply {
		_, err = fmt.Fprintln(out, "Services were not restarted. After a change, restart codename-server@worker.service and codename-server@api.service.")
	}
	return err
}

func (h ociTrustHost) checkInstallation(ctx context.Context, id work.ID) (planeState, error) {
	parent, err := openKeyDirectory(filepath.Join(h.dir, planeRecord))
	if err != nil {
		return planeState{}, errors.New("check the root-owned installation directory and its parents")
	}
	_ = parent.Close()
	state, err := readPlaneForID(h.dir, id)
	if err != nil {
		return planeState{}, err
	}
	if state.Phase != "running" || !state.ManagedBoot {
		return planeState{}, errors.New("a completed, installer-managed control plane is required")
	}
	ids, err := h.lookupRoles()
	if err != nil || !maps.Equal(ids, state.UIDs) {
		return planeState{}, errors.New("restore the original service accounts and UIDs")
	}
	if err := state.checkOCIConfiguration(h.dir); err != nil {
		return planeState{}, err
	}
	return state, h.checkServices(ctx)
}

// Environment files are covered by the installation record. Check the
// original supply settings without reading credentials or rewriting hashes.
func (s planeState) checkOCIConfiguration(dir string) error {
	for _, role := range []string{"api", "worker"} {
		info, err := os.Lstat(filepath.Join(dir, role))
		if err != nil || info.Mode() != os.ModeDir|0o700 || !validate.OwnerIs(info, int64(s.UIDs[role])) {
			return fmt.Errorf("check owner and mode of the %s configuration directory", role)
		}
	}
	for _, f := range s.roleEnvironment(dir) {
		if f.name == "signer/environment" {
			continue
		}
		got, err := readPlaneDigest(filepath.Join(dir, f.name), f.mode, f.uid)
		if err != nil || got != s.Files[f.name] || got.SHA256 != sha256.Sum256(f.data) {
			return fmt.Errorf("missing or customized %s, refusing to override existing settings", f.name)
		}
	}
	const config = "worker/server.json"
	uid := int(s.UIDs["worker"])
	raw, err := readSecretKeyFile(filepath.Join(dir, config), uid, 64<<10)
	var worker productConfig
	if err != nil || s.Files[config] != (planeDigest{sha256.Sum256(raw), 0o400, uid}) ||
		json.Unmarshal(raw, &worker, json.RejectUnknownMembers(true)) != nil ||
		worker.Installation != s.Options.ID || worker.DatabaseDSNFile != filepath.Join(dir, "db/initial/worker.dsn") ||
		worker.SupplyIntake == nil || worker.SupplyIntake.Path != "/run/codename/supply/intake.sock" ||
		worker.SupplyIntake.PeerUID != s.UIDs["api"] || worker.GitHub != nil && worker.GitHub.Intake != *worker.SupplyIntake {
		return errors.New("check the installed worker/server.json and supply intake peer")
	}
	return nil
}

func (s planeState) ociTrustPair(dir string) (ociTrustSet, error) {
	api, apiErr := readInstalledOCIKeys(dir, "api", s.Options.ID, int(s.UIDs["api"]))
	worker, workerErr := readInstalledOCIKeys(dir, "worker", s.Options.ID, int(s.UIDs["worker"]))
	if apiErr != nil || workerErr != nil || !maps.EqualFunc(api, worker, func(a, b ed25519.PublicKey) bool { return bytes.Equal(a, b) }) {
		return nil, errors.New("existing OCI trust files are unsafe, incomplete or inconsistent. Restore both original copies")
	}
	return api, nil
}

// Stage outside the live tree. One same-filesystem rename publishes both
// copies, including the parent directory on the very first registration.
func (s planeState) publishOCIBinding(ctx context.Context, dir string, entry ociTrustedKey, write func(string, int, []byte, int64) error) error {
	base := filepath.Join(dir, ociTrustDir)
	first := absent(base)
	raw, err := json.Marshal([]ociTrustedKey{entry})
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".oci-trust-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	name := ociBindingName(s.Options.ID, raw)
	pair := filepath.Join(stage, name)
	if err := os.Mkdir(pair, 0o700); err != nil {
		return err
	}
	for _, role := range []string{"api", "worker"} {
		if err := write(filepath.Join(pair, role+".json"), int(s.UIDs[role]), raw, ociTrustLimit/ociKeyLimit); err != nil {
			return err
		}
	}
	for _, path := range []string{pair, stage} {
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
		if err := syncCredentialDirectory(path); err != nil {
			return err
		}
	}
	for _, role := range []string{"api", "worker"} {
		got, err := readOCIPairMember(pair, role, s.Options.ID, int(s.UIDs[role]))
		if err != nil || got.ociKeyBinding != entry.ociKeyBinding || !bytes.Equal(got.PublicKey, entry.PublicKey) {
			return fmt.Errorf("could not verify staged %s binding", role)
		}
	}
	from, to := pair, filepath.Join(base, name)
	if first {
		from, to = stage, base
	} else if !ociDirectory(base) {
		return errors.New("trust directory changed during registration")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !absent(to) {
		return errors.New("destination appeared during registration")
	}
	return os.Rename(from, to)
}
