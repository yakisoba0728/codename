//go:build linux

package main

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

var errPending = errors.New("detached signature required")

// The TUF library hands this adapter the exact bytes it will verify. The
// signer can be disconnected: rerun with the same inputs and a raw signature.
// No private key or executable signing command is accepted by this tool.
type detached struct {
	key     crypto.PublicKey
	request string
}

func (d detached) PublicKey(...signature.PublicKeyOption) (crypto.PublicKey, error) {
	return d.key, nil
}

func (d detached) SignMessage(r io.Reader, _ ...signature.SignOption) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(r, maxMetadata+1))
	if err != nil {
		return nil, err
	}
	if len(payload) == 0 || len(payload) > maxMetadata {
		return nil, errors.New("invalid signing request size")
	}
	name := d.request + ".payload"
	original, err := checkedRead(name, maxMetadata)
	if errors.Is(err, os.ErrNotExist) {
		if err = writeNew(name, payload); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if !bytes.Equal(original, payload) {
		return nil, fmt.Errorf("inputs changed since %s was prepared; start in a fresh work directory", name)
	}
	sig, err := checkedRead(d.request+".sig", 8192)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s sha256=%s -> %s.sig", errPending, name, digest(payload), d.request)
	}
	return sig, err
}

type trustRoot = metadata.Metadata[metadata.RootType]

func seal[T metadata.Roles](o options, root *trustRoot, role string, doc *metadata.Metadata[T]) ([]byte, error) {
	index := 0
	if o.spare && (role == metadata.ROOT || role == metadata.TARGETS) {
		index = 1
	}
	ids := root.Signed.Roles[role].KeyIDs
	if len(ids) <= index {
		return nil, fmt.Errorf("no key for %s at index %d", role, index)
	}
	key, err := root.Signed.Keys[ids[index]].ToPublicKey()
	if err != nil {
		return nil, err
	}
	_, err = doc.Sign(detached{key: key, request: filepath.Join(o.work, role)})
	if err != nil {
		return nil, fmt.Errorf("signing %s with key %s: %w", role, ids[index], err)
	}
	if err = root.VerifyDelegate(role, doc); err != nil {
		return nil, err
	}
	return doc.ToBytes(false)
}

type bootstrap struct {
	Expires time.Time `json:"expires"`
}

func (o options) createRoot(now time.Time) error {
	var b bootstrap
	if err := decodeFile(o.plan, &b); err != nil {
		return err
	}
	if o.keys == "" || !b.Expires.After(now) {
		return errors.New("public key directory and a future root expiry required")
	}
	root := metadata.Root(b.Expires.UTC())
	root.Signed.ConsistentSnapshot = false
	for _, role := range []string{metadata.ROOT, metadata.TARGETS, metadata.SNAPSHOT, metadata.TIMESTAMP} {
		files := []string{role + ".pem"}
		if role == metadata.ROOT || role == metadata.TARGETS {
			files = append(files, role+"-spare.pem")
		}
		for _, name := range files {
			if err := addPublicKey(root, role, filepath.Join(o.keys, name)); err != nil {
				return err
			}
		}
		root.Signed.Roles[role].Threshold = 1
	}
	if err := update.ValidateRootRoles(root.Signed); err != nil {
		return err
	}
	raw, err := seal(o, root, metadata.ROOT, root)
	if err != nil {
		return err
	}
	if err = writeNew(o.out, raw); err != nil {
		return err
	}
	fmt.Printf("rootSHA256=%s\n", digest(raw))
	return nil
}

func addPublicKey(root *trustRoot, role, name string) error {
	raw, err := checkedRead(name, 16384)
	if err != nil {
		return err
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return fmt.Errorf("expected one public key in %s", name)
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	key, err := metadata.KeyFromPublicKey(pub)
	if err != nil {
		return err
	}
	count := len(root.Signed.Roles[role].KeyIDs)
	if err = root.Signed.AddKey(key, role); err != nil {
		return err
	}
	if len(root.Signed.Roles[role].KeyIDs) != count+1 {
		return fmt.Errorf("duplicate key for %s", role)
	}
	return nil
}

func readRoot(name, hash string, now time.Time) (*trustRoot, []byte, error) {
	raw, err := checkedRead(name, 512000)
	if err != nil {
		return nil, nil, err
	}
	if digest(raw) != hash {
		return nil, nil, errors.New("root pin mismatch")
	}
	root, err := metadata.Root().FromBytes(raw)
	if err != nil {
		return nil, nil, err
	}
	if root.Signed.ConsistentSnapshot || !root.Signed.Expires.After(now) {
		return nil, nil, errors.New("expected an unexpired root with unversioned targets")
	}
	if err = update.ValidateRootRoles(root.Signed); err != nil {
		return nil, nil, err
	}
	if err = root.VerifyDelegate(metadata.ROOT, root); err != nil {
		return nil, nil, err
	}
	return root, raw, nil
}
