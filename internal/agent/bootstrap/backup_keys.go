package bootstrap

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	backupSeedFile      = "signing.seed"
	backupSignerFile    = "signing.pub"
	backupRecipientFile = "recipient"
)

type backupKeys struct {
	public    ed25519.PublicKey
	private   ed25519.PrivateKey
	recipient string
	recovery  secretvalue.Value
}

func (k *backupKeys) destroy() {
	clear(k.private)
	k.recovery.Destroy()
}

func (k *backupKeys) sign(input []byte) ([]byte, error) {
	if len(k.private) != ed25519.PrivateKeySize {
		return nil, errLocalKeys
	}
	return ed25519.Sign(k.private, input), nil
}

func (k *backupKeys) fingerprint() string {
	data := append(bytes.Clone(k.public), []byte(k.recipient)...)
	return work.Digest(sha256.Sum256(data)).String()
}

func initBackupKeys(dir, recoveryFile string) error {
	recoveryDir := filepath.Dir(recoveryFile)
	if !privateBackupDir(dir) || !privateBackupDir(recoveryDir) || !backupDirsSeparate(dir, recoveryDir) || filepath.Clean(recoveryFile) != recoveryFile {
		return errLocalKeys
	}
	online, err := os.OpenRoot(dir)
	if err != nil {
		return errLocalKeys
	}
	defer func() { _ = online.Close() }()
	offline, err := os.OpenRoot(recoveryDir)
	if err != nil {
		return errLocalKeys
	}
	defer func() { _ = offline.Close() }()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return errLocalKeys
	}
	defer clear(private)
	seed := private.Seed()
	defer clear(seed)
	recipient, identity, err := backupstream.GenerateRecoveryKey()
	if err != nil {
		return errLocalKeys
	}
	defer identity.Destroy()
	return identity.Reveal(func(raw []byte) error {
		files := []struct {
			root *os.Root
			name string
			data []byte
		}{
			{offline, filepath.Base(recoveryFile), raw},
			{online, backupSignerFile, public},
			{online, backupRecipientFile, []byte(recipient)},
			{online, backupSeedFile, seed},
		}
		for index, file := range files {
			if err := backupstream.PublishFile(file.root, file.name, file.data); err != nil {
				failure := errLocalKeys
				for _, created := range files[:index] {
					failure = errors.Join(failure, created.root.Remove(created.name))
				}
				return failure
			}
		}
		return nil
	})
}

func readBackupPublic(dir string) (backupKeys, error) {
	if !privateBackupDir(dir) {
		return backupKeys{}, errLocalKeys
	}
	public, err := config.ReadPrivate(filepath.Join(dir, backupSignerFile))
	if err != nil || len(public) != ed25519.PublicKeySize {
		return backupKeys{}, errLocalKeys
	}
	recipient, err := config.ReadPrivate(filepath.Join(dir, backupRecipientFile))
	if err != nil || !backupstream.CheckpointRecipientValid(string(recipient)) {
		return backupKeys{}, errLocalKeys
	}
	return backupKeys{public: public, recipient: string(recipient)}, nil
}

func readBackupKeys(dir, recoveryFile string, sign bool) (backupKeys, error) {
	keys, err := readBackupPublic(dir)
	if err != nil {
		return backupKeys{}, err
	}
	if sign {
		seed, err := config.ReadPrivate(filepath.Join(dir, backupSeedFile))
		defer clear(seed)
		if err != nil || len(seed) != ed25519.SeedSize {
			return backupKeys{}, errLocalKeys
		}
		keys.private = ed25519.NewKeyFromSeed(seed)
		if !bytes.Equal(keys.private[ed25519.SeedSize:], keys.public) {
			keys.destroy()
			return backupKeys{}, errLocalKeys
		}
		return keys, nil
	}
	if !privateBackupDir(filepath.Dir(recoveryFile)) || !backupDirsSeparate(dir, filepath.Dir(recoveryFile)) {
		return backupKeys{}, errLocalKeys
	}
	raw, err := config.ReadPrivate(recoveryFile)
	defer clear(raw)
	if err != nil {
		return backupKeys{}, errLocalKeys
	}
	keys.recovery = secretvalue.New(raw)
	want, err := backupstream.CheckpointRecipient(keys.recovery)
	if err != nil || want != keys.recipient {
		keys.destroy()
		return backupKeys{}, errLocalKeys
	}
	return keys, nil
}
