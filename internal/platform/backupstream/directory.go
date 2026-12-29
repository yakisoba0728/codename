package backupstream

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

var ErrDirectory = errors.New("cannot publish or read the private encrypted archive")

// Publish complete files only. Linking an exclusively created, synced
// temporary file cannot replace a concurrent operator's existing target.
func PublishFile(root *os.Root, name string, data []byte) error {
	tmp := ".writing-" + rand.Text()
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	_, writeErr := file.Write(data)
	if err = errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err = root.Link(tmp, name); err != nil {
		return err
	}
	if err = syncBackupDirectory(root); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

func syncBackupDirectory(root *os.Root) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func ReadFile(root *os.Root, name string, limit int64) ([]byte, error) {
	file, info, err := validate.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if !validate.OwnedByRootOrUser(info) || info.Mode().Perm() != 0o600 || info.Size() < 1 || info.Size() > limit {
		return nil, ErrDirectory
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return nil, ErrDirectory
	}
	return raw, nil
}

type DirectoryObjects struct {
	Root    *os.Root
	writing string
	parts   uint64
}

func ParseDigest(raw string) (work.Digest, bool) {
	var id work.Digest
	if len(raw) != 64 {
		return id, false
	}
	_, err := hex.Decode(id[:], []byte(raw))
	return id, err == nil && id != (work.Digest{}) && id.String() == raw
}

func backupPart(key string) (string, string, error) {
	parts := strings.Split(key, "/")
	if len(parts) != 3 || parts[0] != "archives" {
		return "", "", ErrDirectory
	}
	if _, ok := ParseDigest(parts[1]); !ok {
		return "", "", ErrDirectory
	}
	if parts[2] != "manifest" && parts[2] != "transfer" {
		value, err := strconv.ParseUint(parts[2], 10, 32)
		if err != nil || strconv.FormatUint(value, 10) != parts[2] {
			return "", "", ErrDirectory
		}
	}
	return parts[1], parts[2], nil
}

func (s *DirectoryObjects) open(id string) (*os.Root, error) {
	info, err := s.Root.Lstat(id)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 || !validate.OwnedByRootOrUser(info) {
		return nil, ErrDirectory
	}
	return s.Root.OpenRoot(id)
}

func (s *DirectoryObjects) Put(ctx context.Context, key string, body []byte) error {
	id, part, err := backupPart(key)
	if err != nil || ctx.Err() != nil || len(body) == 0 || len(body) > ObjectSize {
		return ErrDirectory
	}
	if part == "transfer" {
		return s.putReceipt(id, body)
	}
	if s.writing == "" {
		if part != "0" || s.Root.Mkdir(id, 0o700) != nil {
			return ErrDirectory
		}
		s.writing = id
		if syncBackupDirectory(s.Root) != nil {
			return ErrDirectory
		}
	}
	if s.writing != id {
		return ErrDirectory
	}
	root, err := s.open(id)
	if err != nil {
		return ErrDirectory
	}
	defer func() { _ = root.Close() }()
	if part != "manifest" && part != strconv.FormatUint(s.parts, 10) {
		return ErrDirectory
	}
	if PublishFile(root, part, body) != nil {
		return ErrDirectory
	}
	if part == "manifest" {
		s.writing = ""
		s.parts = 0
	} else {
		s.parts++
	}
	return nil
}

func (s *DirectoryObjects) Get(ctx context.Context, key string) ([]byte, error) {
	id, part, err := backupPart(key)
	if err != nil || ctx.Err() != nil {
		return nil, ErrDirectory
	}
	root, err := s.open(id)
	if err != nil {
		return nil, ErrDirectory
	}
	defer func() { _ = root.Close() }()
	return ReadFile(root, part, ObjectSize)
}

// Only a directory created exclusively by this operation can be discarded.
// A completed archive is retained even when writing its daily receipt fails.
func (s *DirectoryObjects) Abort() error {
	if s.writing == "" {
		return nil
	}
	if _, ok := ParseDigest(s.writing); !ok {
		return ErrDirectory
	}
	root, err := s.open(s.writing)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for n := uint64(0); n < s.parts; n++ {
		if err = root.Remove(strconv.FormatUint(n, 10)); err != nil {
			return err
		}
	}
	if err = s.Root.Remove(s.writing); err != nil {
		return err
	}
	s.writing = ""
	s.parts = 0
	return syncBackupDirectory(s.Root)
}

// Committed distinguishes an interrupted upload (no manifest) from a
// published entry. The caller authenticates the manifest before listing it.
func (s *DirectoryObjects) Committed(id work.Digest) (bool, error) {
	root, err := s.open(id.String())
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	_, err = root.Lstat("manifest")
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
