package bootstrap

import (
	"crypto/ed25519"
	"encoding/json"
	"os"

	"github.com/codename-dev/codename/internal/adapters/registry/attestation"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	ociKeyFileEnv = "CODENAME_OCI_TRUST_KEYS_FILE"
	ociKeyLimit   = 100
	ociTrustLimit = 64 << 10
)

type ociKeyBinding struct {
	Organization work.ID
	Registry     work.ID
	Generation   work.Generation
}

type ociTrustedKey struct {
	ociKeyBinding
	PublicKey []byte
}

func (key ociTrustedKey) valid() bool {
	return key.Organization != (work.ID{}) && key.Registry != (work.ID{}) &&
		key.Generation != 0 && len(key.PublicKey) == ed25519.PublicKeySize
}

func configuredSupplyIntake(enabled, keyFile string) (*SupplyIntakeConfig, error) {
	switch enabled {
	case "":
		if keyFile != "" {
			return nil, errAPIConfiguration
		}
		return nil, nil
	case "1":
	default:
		return nil, errAPIConfiguration
	}
	installation, _ := work.ParseID(os.Getenv("CODENAME_INSTALLATION_ID"))
	keys, err := configuredOCIKeys(keyFileDirectory, "api", keyFile, installation, os.Getenv("CODENAME_DATABASE_DSN_FILE"), os.Geteuid())
	if err != nil {
		return nil, err
	}
	return &SupplyIntakeConfig{OCIVerifier: keys}, nil
}

func readOCITrustKeys(keyFile string) (attestation.OCIKeys, error) {
	raw, err := readAPISecret(keyFile, ociTrustLimit)
	if err != nil {
		return nil, err
	}
	var entries []ociTrustedKey
	if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 || len(entries) > ociKeyLimit {
		return nil, errAPIConfiguration
	}
	keys := make(ociTrustSet, len(entries))
	for _, entry := range entries {
		if !entry.valid() || keys[entry.ociKeyBinding] != nil {
			return nil, errAPIConfiguration
		}
		keys[entry.ociKeyBinding] = entry.PublicKey
	}
	return keys.lookup, nil
}

type ociTrustSet map[ociKeyBinding]ed25519.PublicKey

func (keys ociTrustSet) lookup(org, registryID work.ID, generation work.Generation) (ed25519.PublicKey, bool) {
	key, ok := keys[ociKeyBinding{Organization: org, Registry: registryID, Generation: generation}]
	return key, ok
}
