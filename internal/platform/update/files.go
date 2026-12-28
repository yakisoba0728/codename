//go:build linux

package update

import (
	"crypto/rand"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/validate"
)

func validPath(name string) bool {
	return name != "/" && filepath.IsAbs(name) && filepath.Clean(name) == name && validate.Text(name, 4096) == nil
}

// openParent opens the directory of a configured file after the same trust
// check that execargv applies to executable and working directories.
func openParent(name string) (*os.Root, string, error) {
	if !validPath(name) {
		return nil, "", ErrPolicy
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(name))
	if err != nil {
		return nil, "", err
	}
	if !execargv.TrustedDirectory(dir) {
		return nil, "", ErrPolicy
	}
	root, err := os.OpenRoot(dir)
	return root, filepath.Base(name), err
}

// ReadFile reads a bounded local installation file with safe ownership, mode and a single link.
func ReadFile(name string, limit int64) ([]byte, error) {
	root, base, err := openParent(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !safeFile(info, limit) {
		return nil, ErrPolicy
	}
	file, err := root.OpenFile(base, readStateFileFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !safeFile(opened, limit) {
		return nil, ErrPolicy
	}
	// An unbounded caller may pass MaxInt64. Do not wrap limit+1 and
	// silently report a nonempty installation file as empty.
	raw, err := io.ReadAll(io.LimitReader(file, min(limit, math.MaxInt64-1)+1))
	if int64(len(raw)) > limit {
		return nil, ErrPolicy
	}
	return raw, err
}

func safeFile(info os.FileInfo, limit int64) bool {
	return validate.SingleLink(info) && info.Mode().IsRegular() && validate.OwnedByRootOrUser(info) &&
		info.Mode().Perm()&0o022 == 0 && info.Size() <= limit
}

// Only mutate entries the corresponding read could trust. In particular,
// os.Root.Remove can also delete an empty directory, which is never a state file.
func checkDestination(root *os.Root, base string) error {
	info, err := root.Lstat(base)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !safeFile(info, math.MaxInt64) {
		return ErrPolicy
	}
	return nil
}

// WriteFile atomically replaces a file in a trusted directory and makes the rename durable.
func WriteFile(name string, data []byte, mode os.FileMode) error {
	root, base, err := openParent(name)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := checkDestination(root, base); err != nil {
		return err
	}
	temp := ".update-" + rand.Text()
	file, err := root.OpenFile(temp, createStateFileFlags, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(temp) }()
	if err := writeAndSync(file, data, mode); err != nil {
		return err
	}
	if err := root.Rename(temp, base); err != nil {
		return err
	}
	return syncDirectory(root)
}

func syncDirectory(root *os.Root) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// RemoveFile removes a file from a trusted directory. A missing file is not an error.
func RemoveFile(name string) error {
	root, base, err := openParent(name)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := checkDestination(root, base); err != nil {
		return err
	}
	if err := root.Remove(base); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return syncDirectory(root)
}

func writeAndSync(file *os.File, data []byte, mode os.FileMode) (err error) {
	defer func() { err = errors.Join(err, file.Close()) }()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	return file.Sync()
}
