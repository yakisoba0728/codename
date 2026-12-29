package bootstrap

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/codename-dev/codename/internal/platform/backupstream"
)

// A receipt can suppress another daily run only for the same UTC day,
// signer and approved plan, with both stored ciphertexts still intact.
type backupReceipt struct {
	Plan, Artifact, Manifest string
	Created                  time.Time
	Size                     int64
	Signature                []byte
}

func (r backupReceipt) message() []byte {
	r.Signature = nil
	raw, _ := json.Marshal(r)
	return append([]byte("codename/node-backup-receipt/1\x00"), raw...)
}

func receiptName(plan string, at time.Time) string {
	return "daily-" + plan + "-" + at.UTC().Format(time.DateOnly)
}

func (b *localBackup) record(p nodeBackupPlan, m backupstream.Manifest) error {
	r := backupReceipt{Plan: p.digest(), Artifact: m.Digest.String(), Manifest: m.EncryptedDigest.String(), Created: m.CreatedAt.UTC(), Size: m.Size}
	signature, err := b.keys.sign(r.message())
	if err != nil {
		return errLocalKeys
	}
	r.Signature = signature
	raw, err := json.Marshal(r)
	if err != nil || backupstream.PublishFile(b.objects.Root, receiptName(r.Plan, r.Created), raw) != nil {
		return errLocalArchive
	}
	return nil
}

func (b *localBackup) due(ctx context.Context, p nodeBackupPlan, now time.Time) (bool, error) {
	result, err := b.existingDaily(ctx, p, now)
	if err != nil || result == nil {
		return result == nil && err == nil, err
	}
	return false, json.NewEncoder(b.cmd.output).Encode(result)
}

func (b *localBackup) existingDaily(ctx context.Context, p nodeBackupPlan, now time.Time) (*backupResult, error) {
	plan := p.digest()
	name := receiptName(plan, now)
	data, err := backupstream.ReadFile(b.objects.Root, name, 4096)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var r backupReceipt
	if err != nil || json.Unmarshal(data, &r) != nil || r.Plan != plan || name != receiptName(r.Plan, r.Created) ||
		!ed25519.Verify(b.keys.public, r.message(), r.Signature) {
		return nil, errLocalIntegrity
	}
	artifact, ok := backupstream.ParseDigest(r.Artifact)
	manifest, valid := backupstream.ParseDigest(r.Manifest)
	if !ok || !valid || b.archive.VerifyStored(ctx, artifact, manifest, r.Size) != nil {
		return nil, errLocalIntegrity
	}
	return &backupResult{Status: "already-captured", ID: r.Artifact, Created: r.Created, Size: r.Size}, nil
}
