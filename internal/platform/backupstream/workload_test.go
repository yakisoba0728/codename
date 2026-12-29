package backupstream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestWorkloadArchivesBindOriginAndRejectControlPlaneRestore(t *testing.T) {
	ctx := t.Context()
	objects := memoryObjects{}
	a, err := NewArchive(objects, privateDir(t), ObjectSize)
	must(t, err)
	pub, sign := newSigningKey(t)
	recipient, identity, err := GenerateRecoveryKey()
	must(t, err)
	t.Cleanup(identity.Destroy)
	origin := work.BackupOrigin{Installation: installation, Organization: work.ID{2}, Target: work.ID{3}, Environment: work.ID{4}, Application: work.ID{5}, Resource: work.ID{6}, Revision: work.ID{7}, Claim: work.ID{8}, Generation: 2, Fence: 1, Image: work.Digest{1}, Database: "postgres"}
	data := []byte("PGDMP test authenticated bytes")
	dump := dumpFunc(func(_ context.Context, w io.Writer) error { _, err := w.Write(data); return err })
	create := func(source WorkloadDump) (Manifest, error) {
		return a.CreateWorkload(ctx, source, now, recipient, sign)
	}
	m, err := create(WorkloadDump{Origin: origin, Database: dump})
	must(t, err)
	must(t, a.VerifyStored(ctx, m.Digest, m.EncryptedDigest, m.Size))
	m, err = a.LoadManifest(ctx, m.Digest, installation, pub, identity)
	must(t, err)
	if m.Workload == nil || *m.Workload != origin || m.Database != nil {
		t.Fatal("wrong manifest profile")
	}
	var got bytes.Buffer
	receive := restoreFunc(func(_ context.Context, r io.Reader) error { _, err := got.ReadFrom(r); return err })
	requireError(t, a.Restore(ctx, m, installation, pub, identity, receive), ErrManifest)
	requireError(t, a.Verify(ctx, m, installation, pub, identity), ErrManifest)
	reject := origin
	reject.Generation++
	requireError(t, a.ReadWorkload(ctx, m, reject, pub, identity, receive), ErrManifest)
	stripped := m
	stripped.Workload = nil
	requireError(t, a.Restore(ctx, stripped, installation, pub, identity, receive), ErrManifest)
	if got.Len() != 0 {
		t.Fatal("delivered unapproved bytes")
	}
	must(t, a.ReadWorkload(ctx, m, origin, pub, identity, receive))
	if !bytes.Equal(got.Bytes(), data) {
		t.Fatal("mismatched bytes")
	}
	got.Reset()
	objects["archives/"+m.Digest.String()+"/0"][0] ^= 1
	requireError(t, a.VerifyStored(ctx, m.Digest, m.EncryptedDigest, m.Size), ErrIntegrity)
	requireError(t, a.ReadWorkload(ctx, m, origin, pub, identity, receive), ErrIntegrity)
	if got.Len() != 0 {
		t.Fatal("delivered corrupt bytes")
	}

	origin.Database = ""
	volume := volumeSourceFunc(func(ctx context.Context, w io.Writer) (work.VolumeEvidence, error) {
		return work.VolumeEvidence{Claim: work.ID{8}, Entries: 1, Content: work.Digest{1}}, dump(ctx, w)
	})
	v, err := create(WorkloadDump{Origin: origin, Volume: volume})
	must(t, err)
	if v.Volume == nil || v.Volume.Claim != origin.Claim {
		t.Fatal("missing volume proof")
	}
	must(t, a.ReadWorkload(ctx, v, origin, pub, identity, receive))
	requireError(t, a.RestoreVolume(ctx, v, installation, origin.Organization, origin.Claim, pub, identity, &recordingVolume{}), ErrManifest)
	origin.Claim = work.ID{9}
	for _, source := range []WorkloadDump{{Origin: origin, Database: dump}, {Origin: origin, Volume: volume}, {Origin: origin, Volume: volume, Database: dump}, {}} {
		if _, err := create(source); !errors.Is(err, ErrManifest) {
			t.Fatalf("invalid origin accepted: %v", err)
		}
	}
}
