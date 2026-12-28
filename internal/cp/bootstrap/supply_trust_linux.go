package bootstrap

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/codename-dev/codename/internal/adapters/registry/attestation"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const ociTrustDir = "oci-trust.d"

// An explicitly configured key file (even an empty override) always takes
// precedence. Only the installed role's normal database path opts into the
// root-published bindings. An installation without bindings behaves as before.
func configuredOCIKeys(dir, role, keyFile string, id work.ID, database string, uid int) (attestation.OCIKeys, error) {
	if keyFile != "" {
		return readOCITrustKeys(keyFile)
	}
	if _, set := os.LookupEnv(ociKeyFileEnv); set || database != filepath.Join(dir, "db/initial", role+".dsn") {
		return nil, nil
	}
	keys, err := readInstalledOCIKeys(dir, role, id, uid)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	return keys.lookup, nil
}

// The CI trust file contains exactly one binding. Reject unknown fields
// (including private material), duplicate members and non-CLI generations.
func parseOCIBinding(raw []byte) (ociTrustedKey, error) {
	var entries []ociTrustedKey
	if json.Unmarshal(raw, &entries, json.RejectUnknownMembers(true)) != nil || len(entries) != 1 {
		return ociTrustedKey{}, errAPIConfiguration
	}
	entry := entries[0]
	if !entry.valid() || entry.Generation > math.MaxInt64 ||
		[ed25519.PublicKeySize]byte(entry.PublicKey) == [ed25519.PublicKeySize]byte{} {
		return ociTrustedKey{}, errAPIConfiguration
	}
	return entry, nil
}

// Each role can read only its copy. The root-owned directory name commits to
// both its exact contents and the installation, independently of either UID.
func ociBindingName(id work.ID, raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(append(id[:], raw...)))
}

func ociDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode() == os.ModeDir|0o755 && validate.OwnedByRoot(info)
}

func readOCIPairMember(path, role string, id work.ID, uid int) (ociTrustedKey, error) {
	if !ociDirectory(path) {
		return ociTrustedKey{}, errAPIConfiguration
	}
	files, err := os.ReadDir(path)
	if err != nil || len(files) != 2 || files[0].Name() != "api.json" || files[1].Name() != "worker.json" {
		return ociTrustedKey{}, errAPIConfiguration
	}
	for _, file := range files {
		info, err := file.Info()
		if err != nil || info.Mode() != 0o400 || !validate.SingleLink(info) {
			return ociTrustedKey{}, errAPIConfiguration
		}
	}
	// Bound the aggregate bytes as well as the number of bindings.
	raw, err := readSecretKeyFile(filepath.Join(path, role+".json"), uid, ociTrustLimit/ociKeyLimit)
	if err != nil || ociBindingName(id, raw) != filepath.Base(path) {
		return ociTrustedKey{}, errAPIConfiguration
	}
	return parseOCIBinding(raw)
}

func readInstalledOCIKeys(dir, role string, id work.ID, uid int) (ociTrustSet, error) {
	base := filepath.Join(dir, ociTrustDir)
	if absent(base) {
		return nil, nil
	}
	root, err := openKeyDirectory(base)
	if err != nil {
		return nil, errAPIConfiguration
	}
	_ = root.Close()
	if id == (work.ID{}) || !ociDirectory(dir) || !ociDirectory(base) {
		return nil, errAPIConfiguration
	}
	bindings, err := os.ReadDir(base)
	if err != nil || len(bindings) == 0 || len(bindings) > ociKeyLimit {
		return nil, errAPIConfiguration
	}
	keys := make(ociTrustSet, len(bindings))
	for _, binding := range bindings {
		entry, err := readOCIPairMember(filepath.Join(base, binding.Name()), role, id, uid)
		if err != nil || keys[entry.ociKeyBinding] != nil {
			return nil, errAPIConfiguration
		}
		keys[entry.ociKeyBinding] = entry.PublicKey
	}
	return keys, nil
}
