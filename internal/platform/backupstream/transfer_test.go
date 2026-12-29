package backupstream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func signedTransfer(t *testing.T, objects Objects) (*Archive, Manifest, WorkloadTrust) {
	t.Helper()
	pub, sign := newSigningKey(t)
	trust := WorkloadTrust{Installation: installation, Organization: work.ID{2}, Key: pub}
	source, err := NewArchive(objects, privateDir(t), 3*ObjectSize)
	must(t, err)
	recipient, identity, err := GenerateRecoveryKey()
	must(t, err)
	defer identity.Destroy()
	origin := work.BackupOrigin{Installation: installation, Organization: trust.Organization, Environment: work.ID{3}, Application: work.ID{4}, Target: work.ID{5}, Resource: work.ID{6}, Revision: work.ID{7}, Claim: work.ID{8}, Image: work.Digest{9}, Generation: 1, Fence: 1, Database: "private_database"}
	dump := dumpFunc(func(_ context.Context, dst io.Writer) error {
		_, err := dst.Write(bytes.Repeat([]byte("fixture"), ObjectSize/7+1))
		return err
	})
	m, err := source.CreateWorkload(t.Context(), WorkloadDump{Origin: origin, Database: dump}, now, recipient, sign)
	must(t, err)
	must(t, source.SealWorkload(t.Context(), m, trust, sign))
	return source, m, trust
}

func TestTransferOnlyPublishesAuthenticatedWorkloadCiphertext(t *testing.T) {
	store := memoryObjects{}
	source, m, trust := signedTransfer(t, store)
	ctx := t.Context()
	receipt := store[transferKey(m.Digest)]
	if bytes.Contains(receipt, []byte("private_database")) || bytes.Contains(receipt, []byte(installation.String())) {
		t.Fatal("receipt exposed metadata")
	}
	target := memoryObjects{}
	dst, err := NewArchive(target, privateDir(t), 3*ObjectSize)
	must(t, err)
	other := trust
	other.Organization = work.ID{4}
	_, err = source.TransferWorkload(ctx, dst, m.Digest, other)
	requireError(t, err, ErrIntegrity)
	other = trust
	other.Installation = work.ID{8}
	_, err = source.TransferWorkload(ctx, dst, m.Digest, other)
	requireError(t, err, ErrIntegrity)
	other = trust
	other.Key, _ = newSigningKey(t)
	_, err = source.TransferWorkload(ctx, dst, m.Digest, other)
	requireError(t, err, ErrIntegrity)
	for key, part := range store {
		part[0] ^= 1
		if _, err = source.TransferWorkload(ctx, dst, m.Digest, trust); err == nil || len(target) != 0 {
			t.Fatalf("corruption reached destination for %s", key)
		}
		part[0] ^= 1
	}
	dst.maxSize = m.Size - 1
	_, err = source.TransferWorkload(ctx, dst, m.Digest, trust)
	requireError(t, err, ErrArchiveSize)
	dst.maxSize = m.Size
	n, err := source.TransferWorkload(ctx, dst, m.Digest, trust)
	must(t, err)
	if n != m.Size || len(store) != len(target) {
		t.Fatal("incomplete copy")
	}
	for key, want := range store {
		if !bytes.Equal(want, target[key]) {
			t.Fatalf("changed bytes in %s", key)
		}
	}
	_, err = dst.VerifyTransfer(ctx, m.Digest, trust)
	must(t, err)
}

func TestImportDirectoryResumesIdenticalPartsWithoutReplacingFiles(t *testing.T) {
	objects := memoryObjects{}
	source, m, trust := signedTransfer(t, objects)
	dir := privateDir(t)
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer func() { _ = root.Close() }()
	imported := ImportDirectory{&DirectoryObjects{Root: root}}
	destination, err := NewArchive(imported, dir, 3*ObjectSize)
	must(t, err)
	key := "archives/" + m.Digest.String() + "/0"
	ctx := t.Context()
	must(t, imported.Put(ctx, key, objects[key]))
	if committed, err := imported.Committed(m.Digest); err != nil || committed {
		t.Fatal("partial import published")
	}
	if err := imported.Put(ctx, key, []byte("conflict")); !errors.Is(err, ErrIntegrity) {
		t.Fatal("conflict accepted")
	}
	for range 2 {
		_, err = source.TransferWorkload(ctx, destination, m.Digest, trust)
		must(t, err)
	}
	if committed, err := imported.Committed(m.Digest); err != nil || !committed {
		t.Fatal("complete import missing")
	}
	_, err = destination.VerifyTransfer(ctx, m.Digest, trust)
	must(t, err)
	must(t, root.Remove(m.Digest.String()+"/0"))
	if _, err = source.TransferWorkload(ctx, destination, m.Digest, trust); err == nil {
		t.Fatal("modified already published import")
	}
}
