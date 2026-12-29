package backup

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

// The control plane transport and the local node archive use one stream codec.
// Keep the control plane's storage adapters and credentials out of the agent.
const ObjectSize = backupstream.ObjectSize

type (
	Archive         = backupstream.Archive
	Manifest        = backupstream.Manifest
	Objects         = backupstream.Objects
	DumpSource      = backupstream.DumpSource
	RestoreTarget   = backupstream.RestoreTarget
	VolumeSource    = backupstream.VolumeSource
	VolumeTarget    = backupstream.VolumeTarget
	KeyFiles        = backupstream.KeyFiles
	KeyFileSource   = backupstream.KeyFileSource
	KeyFileTarget   = backupstream.KeyFileTarget
	KeyFileManifest = backupstream.KeyFileManifest
)

var (
	ErrManifest          = backupstream.ErrManifest
	ErrIntegrity         = backupstream.ErrIntegrity
	ErrObjectRead        = backupstream.ErrObjectRead
	ErrArchiveSize       = backupstream.ErrArchiveSize
	ErrIncompleteRestore = backupstream.ErrIncompleteRestore
)

func privateDirectory(dir string) bool { return backupstream.CheckPrivateDirectory(dir) == nil }

func NewArchive(objects Objects, dir string, maxSize int64) (*Archive, error) {
	return backupstream.NewArchive(objects, dir, maxSize)
}

func GenerateRecoveryKey() (string, secretvalue.Value, error) {
	return backupstream.GenerateRecoveryKey()
}

func CheckpointSigningSnapshot(ctx context.Context) *work.BackupCheckpointKey {
	return backupstream.CheckpointSigningSnapshot(ctx)
}

func CheckpointRecipientValid(recipient string) bool {
	return backupstream.CheckpointRecipientValid(recipient)
}

func CheckpointRecipient(identity secretvalue.Value) (string, error) {
	return backupstream.CheckpointRecipient(identity)
}

func WrapCheckpointKey(ref work.BackupCheckpointKey, seed []byte, recipient string) ([]byte, error) {
	return backupstream.WrapCheckpointKey(ref, seed, recipient)
}

func OpenCheckpointKey(raw []byte, identity secretvalue.Value, ref work.BackupCheckpointKey) ([]byte, error) {
	return backupstream.OpenCheckpointKey(raw, identity, ref)
}
