package backupstream

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"io"
	"time"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

const workloadPurpose = "codename/node-workload-backup-manifest/1\x00"

func (m Manifest) validOrigin() bool {
	origin := m.Workload
	if origin == nil {
		return true
	}
	if !origin.Valid() || m.Database != nil || m.KeyFiles != nil || m.Installation != origin.Installation || m.Organization == nil || *m.Organization != origin.Organization {
		return false
	}
	if origin.Database != "" {
		return m.Volume == nil
	}
	return m.Volume != nil && m.Volume.Valid() && m.Volume.Claim == origin.Claim
}

// WorkloadDump supplies exactly one logical PostgreSQL or stopped-volume stream.
type WorkloadDump struct {
	Origin   work.BackupOrigin
	Database DumpSource
	Volume   VolumeSource
}

func (a *Archive) CreateWorkload(ctx context.Context, source WorkloadDump, at time.Time, recipient string, sign func([]byte) ([]byte, error)) (Manifest, error) {
	origin := source.Origin
	if !origin.Valid() || (origin.Database != "") != (source.Database != nil) || (source.Volume != nil) == (source.Database != nil) {
		return Manifest{}, ErrManifest
	}
	dump := func(ctx context.Context, out io.Writer, m *Manifest) error {
		m.Workload = &origin
		var err error
		if source.Volume != nil {
			err = volumeDump(source.Volume)(ctx, out, m)
		} else {
			err = source.Database.Dump(ctx, out)
		}
		if err != nil {
			return err
		}
		if !m.validOrigin() {
			return ErrManifest
		}
		return nil
	}
	return a.create(ctx, dump, origin.Installation, &origin.Organization, at, recipient, sign, nil)
}

// ReadWorkload authenticates the full stream before passing any bytes to
// the verifier or fresh-target restorer. The caller must bind the exact
// signed origin to the local enrollment and the approved operation.
func (a *Archive) ReadWorkload(ctx context.Context, m Manifest, origin work.BackupOrigin, key ed25519.PublicKey, recovery secretvalue.Value, target RestoreTarget) error {
	if target == nil || m.Workload == nil || *m.Workload != origin {
		return ErrManifest
	}
	return a.open(ctx, m, origin.Installation, key, recovery, target, nil)
}

// VerifyStored checks both ciphertext digests against an independently
// signed receipt. Daily scheduling can check an existing archive while
// the recovery identity remains offline.
func (a *Archive) VerifyStored(ctx context.Context, artifact, manifest work.Digest, size int64) error {
	if artifact == (work.Digest{}) || manifest == (work.Digest{}) || size <= 0 || size > a.maxSize {
		return ErrManifest
	}
	raw, err := a.readObject(ctx, manifestKey(artifact))
	if err != nil {
		return err
	}
	if sha256.Sum256(raw) != manifest {
		return ErrIntegrity
	}
	return a.download(ctx, Manifest{Digest: artifact, Size: size}, io.Discard)
}
