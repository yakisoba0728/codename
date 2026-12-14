package backup

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type volumeSourceFunc func(context.Context, io.Writer) (ports.BackupVolumeEvidence, error)

func (f volumeSourceFunc) DumpVolume(ctx context.Context, w io.Writer) (ports.BackupVolumeEvidence, error) {
	return f(ctx, w)
}

type recordingVolume struct {
	preflight, restored []byte
	evidence            ports.BackupVolumeEvidence
}

func (v *recordingVolume) PreflightVolume(_ context.Context, r io.Reader, evidence ports.BackupVolumeEvidence) (err error) {
	v.preflight, err = io.ReadAll(r)
	v.evidence = evidence
	return err
}

func (v *recordingVolume) RestoreVolume(_ context.Context, r io.Reader, _ ports.BackupVolumeEvidence) (err error) {
	v.restored, err = io.ReadAll(r)
	return err
}

func TestVolumeArchiveIsBoundToOrganizationAndClaim(t *testing.T) {
	ctx := t.Context()
	archive, err := NewArchive(memoryObjects{}, privateDir(t), 4*ObjectSize)
	must(t, err)
	recipient, identity, err := GenerateRecoveryKey()
	must(t, err)
	t.Cleanup(identity.Destroy)
	key, sign := newSigningKey(t)
	org, claim := work.ID{8}, work.ID{9}
	payload := []byte("volume tar fixture")
	evidence := ports.BackupVolumeEvidence{Claim: claim, Entries: 3, Content: work.Digest{4}}
	source := volumeSourceFunc(func(_ context.Context, out io.Writer) (ports.BackupVolumeEvidence, error) {
		_, err := out.Write(payload)
		return evidence, err
	})
	_, err = archive.CreateVolume(ctx, source, installation, work.ID{}, now, recipient, sign)
	requireError(t, err, ErrManifest)
	m, err := archive.CreateVolume(ctx, source, installation, org, now, recipient, sign)
	must(t, err)
	loaded, err := archive.LoadManifest(ctx, m.Digest, installation, key, identity)
	must(t, err)
	if loaded.Volume == nil || *loaded.Volume != evidence {
		t.Fatalf("signed volume evidence = %+v", loaded.Volume)
	}

	target := &recordingVolume{}
	must(t, archive.RestoreVolume(ctx, loaded, installation, org, claim, key, identity, target))
	if !bytes.Equal(target.preflight, payload) || !bytes.Equal(target.restored, payload) || target.evidence != evidence {
		t.Fatalf("volume restore saw %q / %q with %+v", target.preflight, target.restored, target.evidence)
	}

	requireError(t, archive.RestoreVolume(ctx, loaded, installation, work.ID{7}, claim, key, identity, target), ErrManifest)
	requireError(t, archive.RestoreVolume(ctx, loaded, installation, org, work.ID{7}, key, identity, target), ErrManifest)
	reject := restoreFunc(func(context.Context, io.Reader) error {
		t.Fatal("volume archive reached a CP restore")
		return nil
	})
	requireError(t, archive.Restore(ctx, loaded, installation, key, identity, reject), ErrManifest)
	tampered := loaded
	tampered.Volume = &ports.BackupVolumeEvidence{Claim: claim, Entries: 3, Content: work.Digest{5}}
	requireError(t, archive.RestoreVolume(ctx, tampered, installation, org, claim, key, identity, target), ErrManifest)

	invalid := volumeSourceFunc(func(context.Context, io.Writer) (ports.BackupVolumeEvidence, error) {
		return ports.BackupVolumeEvidence{Claim: claim}, nil
	})
	_, err = archive.CreateVolume(ctx, invalid, installation, org, now, recipient, sign)
	requireError(t, err, ErrManifest)
}
