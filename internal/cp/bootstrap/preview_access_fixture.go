//go:build integration

package bootstrap

import (
	"context"
	"crypto/ed25519"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/rest"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

// PreviewAccessFixture keeps the real approval, signer, state and credential
// verification paths. Only the authenticated process transport is in-process.
func PreviewAccessFixture(store *postgres.Store, scope previewaccess.Scope, key previewaccess.SigningKey, publish func(string) error) (*rest.PreviewAccess, func(context.Context) error) {
	service := &previewSigner{cfg: scope, key: key, review: store.ReviewPreviewAccess, publish: publish, serial: make(chan struct{}, 1)}
	public := key.PublicKey()
	access := &rest.PreviewAccess{Scope: scope, Key: ed25519.PublicKey(public[:]), Sign: service.issue}
	return access, func(ctx context.Context) error { _, err := service.update(ctx, work.ID{}); return err }
}
