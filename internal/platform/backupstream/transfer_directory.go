package backupstream

import (
	"bytes"
	"context"
	"errors"
	"os"
)

// ImportDirectory is used only after checking a signed transfer snapshot.
// Identical parts from an interrupted transfer may be reused. No existing
// bytes are overwritten or deleted, even on failure or concurrent import.
type ImportDirectory struct{ *DirectoryObjects }

func (s ImportDirectory) Put(ctx context.Context, key string, body []byte) error {
	id, part, err := backupPart(key)
	if err != nil || ctx.Err() != nil || len(body) == 0 || len(body) > ObjectSize {
		return ErrDirectory
	}
	if part == "transfer" {
		return s.putReceipt(id, body)
	}
	if part == "0" {
		err = s.Root.Mkdir(id, 0o700)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return ErrDirectory
		}
		if err == nil && syncBackupDirectory(s.Root) != nil {
			return ErrDirectory
		}
	}
	root, err := s.open(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if _, err = root.Lstat("manifest"); err == nil {
		return compareStoredPart(root, part, body)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ErrDirectory
	}
	return publishImmutablePart(root, part, body)
}

func (s *DirectoryObjects) putReceipt(id string, body []byte) error {
	if len(body) > 4096 || s.writing != "" {
		return ErrDirectory
	}
	root, err := s.open(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if _, err = ReadFile(root, "manifest", ObjectSize); err != nil {
		return ErrDirectory
	}
	return publishImmutablePart(root, "transfer", body)
}

func publishImmutablePart(root *os.Root, name string, body []byte) error {
	err := PublishFile(root, name, body)
	if errors.Is(err, os.ErrExist) {
		return compareStoredPart(root, name, body)
	}
	return err
}

func compareStoredPart(root *os.Root, name string, body []byte) error {
	existing, err := ReadFile(root, name, ObjectSize)
	if err != nil || !bytes.Equal(existing, body) {
		return ErrIntegrity
	}
	return nil
}
