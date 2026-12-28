package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

const ciKeyFlag = "ci-key-file"

func createCIKey(cmd *cobra.Command) error {
	out, err := newSecretOutput(cmd, ciKeyFlag)
	if err != nil {
		return err
	}
	defer out.close()
	_, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	defer clear(private)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	defer clear(der)
	if err := pem.Encode(out.file, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	if err := out.seal(); err != nil {
		return err
	}
	out.written = true
	return nil
}

// Only a dedicated Ed25519 PKCS#8 file is accepted. A raw public key, seed
// or the CP's work signing key is not an input format for this command.
func readCIKey(path string) (ed25519.PrivateKey, error) {
	invalid := invalidOption(ciKeyFlag)
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, invalid
	}
	defer func() { _ = root.Close() }()
	file, info, err := validate.OpenRegular(root, filepath.Base(path))
	if err != nil {
		return nil, invalid
	}
	defer func() { _ = file.Close() }()
	const maximum = 4096
	if info.Size() > maximum || !validate.AllowsFile(file, validate.PrivateFile) {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(file, maximum+1))
	defer clear(data)
	if err != nil || len(data) > maximum {
		return nil, invalid
	}
	return parseCIKey(data)
}

func parseCIKey(data []byte) (ed25519.PrivateKey, error) {
	invalid := invalidOption(ciKeyFlag)
	data = bytes.TrimSpace(data)
	if !bytes.HasPrefix(data, []byte("-----BEGIN PRIVATE KEY-----")) ||
		bytes.Count(data, []byte("-----BEGIN ")) != 1 {
		return nil, invalid
	}
	block, rest := pem.Decode(data)
	if block == nil {
		return nil, invalid
	}
	defer clear(block.Bytes)
	if block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, invalid
	}
	raw, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := raw.(ed25519.PrivateKey)
	if err != nil || !ok || len(key) != ed25519.PrivateKeySize {
		return nil, invalid
	}
	return key, nil
}
