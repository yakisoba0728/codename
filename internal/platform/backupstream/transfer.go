package backupstream

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"

	"github.com/codename-dev/codename/internal/platform/work"
)

// WorkloadTrust is local configuration. Neither the verification key nor the
// installation and organization are taken from the object store.
type WorkloadTrust struct {
	Installation, Organization work.ID
	Key                        ed25519.PublicKey
}

// A second signature lets an offline transfer process authenticate ciphertext
// without ever needing a decryption identity or a signing key. Keep workload
// names, scope IDs and the original signed manifest inside the age envelope.
type transferReceipt struct {
	Artifact, Manifest string
	Bytes              int64
	Signature          []byte
}

func transferKey(id work.Digest) string { return "archives/" + id.String() + "/transfer" }

func (r transferReceipt) message(t WorkloadTrust) []byte {
	r.Signature = nil
	encoded, _ := json.Marshal(r)
	msg := append([]byte("codename/node-workload-transfer/1\x00"), t.Installation[:]...)
	msg = append(msg, t.Organization[:]...)
	return append(msg, encoded...)
}

func (t WorkloadTrust) valid() bool {
	return t.Installation != (work.ID{}) && t.Organization != (work.ID{}) && len(t.Key) == ed25519.PublicKeySize
}

// SealWorkload also supports archives created before offline transfer was
// available. Callers must first create or decrypt and authenticate the manifest.
func (a *Archive) SealWorkload(ctx context.Context, m Manifest, trust WorkloadTrust, sign func([]byte) ([]byte, error)) error {
	if !trust.valid() || sign == nil || m.Workload == nil || m.Workload.Organization != trust.Organization ||
		a.checkManifest(m, trust.Installation, trust.Key) != nil {
		return ErrManifest
	}
	if err := a.VerifyStored(ctx, m.Digest, m.EncryptedDigest, m.Size); err != nil {
		return err
	}
	r := transferReceipt{Artifact: m.Digest.String(), Manifest: m.EncryptedDigest.String(), Bytes: m.Size}
	message := r.message(trust)
	sig, err := sign(message)
	if err != nil || !ed25519.Verify(trust.Key, message, sig) {
		return ErrIntegrity
	}
	r.Signature = sig
	raw, err := json.Marshal(r)
	if err != nil {
		return ErrIntegrity
	}
	return a.putObject(ctx, transferKey(m.Digest), raw)
}

func (a *Archive) readTransfer(ctx context.Context, id work.Digest, trust WorkloadTrust) (Manifest, []byte, error) {
	var m Manifest
	if id == (work.Digest{}) || !trust.valid() {
		return m, nil, ErrManifest
	}
	raw, err := a.readObject(ctx, transferKey(id))
	if err != nil {
		return m, nil, err
	}
	var r transferReceipt
	if len(raw) > 4096 || json.Unmarshal(raw, &r) != nil {
		return m, nil, ErrIntegrity
	}
	canonical, err := json.Marshal(r)
	digest, ok := ParseDigest(r.Manifest)
	if err != nil || !ok || !bytes.Equal(canonical, raw) || r.Artifact != id.String() || r.Bytes < 1 ||
		!ed25519.Verify(trust.Key, r.message(trust), r.Signature) {
		return m, nil, ErrIntegrity
	}
	if r.Bytes > a.maxSize {
		return m, nil, ErrArchiveSize
	}
	return Manifest{Digest: id, EncryptedDigest: digest, Size: r.Bytes}, raw, nil
}

// VerifyTransfer reads every ciphertext byte, including the sealed manifest.
func (a *Archive) VerifyTransfer(ctx context.Context, id work.Digest, trust WorkloadTrust) (int64, error) {
	m, _, err := a.readTransfer(ctx, id, trust)
	if err != nil {
		return 0, err
	}
	if err = a.VerifyStored(ctx, id, m.EncryptedDigest, m.Size); err != nil {
		return 0, err
	}
	return m.Size, nil
}

// TransferWorkload accepts only a signed, size-bounded workload archive. No
// key or object name comes from a listing. Authenticate a private snapshot
// before writing anything, then read back the destination before committing.
func (a *Archive) TransferWorkload(ctx context.Context, dst *Archive, id work.Digest, trust WorkloadTrust) (int64, error) {
	m, receipt, err := a.readTransfer(ctx, id, trust)
	if err != nil {
		return 0, err
	}
	if dst == nil || m.Size > dst.maxSize {
		return 0, ErrArchiveSize
	}
	sealed, err := a.readObject(ctx, manifestKey(id))
	if err != nil {
		return 0, err
	}
	if sha256.Sum256(sealed) != m.EncryptedDigest {
		return 0, ErrIntegrity
	}
	err = a.withScratch(func(file *os.File) error {
		if err := checkScratchSpace(file, m.Size); err != nil {
			return err
		}
		if err := a.download(ctx, m, file); err != nil {
			return err
		}
		if err := dst.upload(ctx, m, file); err != nil {
			return err
		}
		return dst.download(ctx, m, io.Discard)
	})
	if err != nil {
		return 0, err
	}
	if err = dst.publishTransferPart(ctx, manifestKey(id), sealed); err != nil {
		return 0, err
	}
	if err = dst.publishTransferPart(ctx, transferKey(id), receipt); err != nil {
		return 0, err
	}
	return m.Size, nil
}

func (a *Archive) publishTransferPart(ctx context.Context, key string, body []byte) error {
	if err := a.putObject(ctx, key, body); err != nil {
		return err
	}
	stored, err := a.readObject(ctx, key)
	if err != nil {
		return err
	}
	if !bytes.Equal(stored, body) {
		return ErrIntegrity
	}
	return nil
}
