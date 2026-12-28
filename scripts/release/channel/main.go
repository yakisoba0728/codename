//go:build linux

// Command channel prepares a local, signed TUF repository. Private keys and
// network publication are deliberately outside the staging process.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/codename-dev/codename/internal/platform/update"
)

const (
	identity    = "https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main"
	issuer      = "https://token.actions.githubusercontent.com"
	maxMetadata = 2 << 20
)

type options struct {
	root, keys, plan, previous, bundle, work, out string
	cosign, trustedRoot                           string
	spare                                         bool
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errPending) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "root" && args[0] != "stage") {
		return errors.New("usage: channel root|stage -plan FILE -work DIR -out PATH [options]")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var o options
	f.StringVar(&o.plan, "plan", "", "reviewed JSON plan")
	f.StringVar(&o.work, "work", "", "private directory for signing requests and detached signatures")
	f.StringVar(&o.out, "out", "", "new root file or repository directory")
	f.BoolVar(&o.spare, "spare", false, "select the second offline public key")
	if args[0] == "root" {
		f.StringVar(&o.keys, "keys", "", "directory of role public key PEM files")
	} else {
		f.StringVar(&o.root, "root", "", "trusted TUF root file pinned by the plan")
		f.StringVar(&o.previous, "previous", "", "previous signed repository directory")
		f.StringVar(&o.bundle, "bundle", "", "directory of the signed RC to promote")
		f.StringVar(&o.cosign, "cosign", "", "absolute path to the approved Cosign executable")
		f.StringVar(&o.trustedRoot, "trusted-root", "", "absolute path to the Sigstore trusted root")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || o.plan == "" || o.work == "" || o.out == "" {
		return errors.New("plan, work and out are required, with no positional arguments")
	}
	if err := privateWork(o.work); err != nil {
		return err
	}
	if err := newPath(o.out); err != nil {
		return err
	}
	now := time.Now().UTC()
	if args[0] == "root" {
		return o.createRoot(now)
	}
	var p plan
	if err := decodeFile(o.plan, &p); err != nil {
		return err
	}
	var verify update.SignatureVerifier
	if p.Promotion != nil {
		var err error
		verify, err = (update.KeylessPolicy{Identity: identity, Issuer: issuer, Executable: o.cosign, TrustedRoot: o.trustedRoot}).Verifier()
		if err != nil {
			return err
		}
	}
	return o.stage(ctx, p, now, verify)
}

func privateWork(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("signing directory must be private (0700)")
	}
	return nil
}

func newPath(name string) error {
	if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return fmt.Errorf("refusing to replace %s", name)
}

func decodeFile(path string, dst any) error {
	data, err := checkedRead(path, maxMetadata)
	if err != nil {
		return err
	}
	return decode(data, dst)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func decode(data []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func checkedRead(name string, limit int64) ([]byte, error) {
	f, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readAt(f, filepath.Base(name), limit)
}

func readAt(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > limit {
		return nil, fmt.Errorf("invalid file or size for %s", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("file changed while reading %s", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() {
		return nil, fmt.Errorf("size changed while reading %s", name)
	}
	return data, nil
}

func writeNew(name string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}
