package postgres

import (
	"context"
	"errors"

	"github.com/codename-dev/codename/internal/domain/identity"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
)

func (r *identityRows) PasskeyOrigin(ctx context.Context, subject model.SubjectID) (string, error) {
	if r.owner.store.role != API || r.tenant != nil {
		return "", errcode.AUTH002
	}
	installation := postgresID(r.owner.installation)
	org, err := r.q.OwnerOrganization(ctx, installation)
	if err != nil {
		return "", lookupError(err)
	}
	if err := r.q.BindIdentityOrganization(ctx, org); err != nil {
		return "", lookupError(err)
	}
	origin, err := r.q.PasskeyAdministrator(ctx, sqlgen.PasskeyAdministratorParams{
		InstallationID: installation, UserID: postgresID(work.ID(subject)),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errcode.AUTH002
	}
	return origin, lookupError(err)
}

func (r *identityRows) ActivePasskeys(ctx context.Context, subject model.SubjectID) ([]identity.PasskeyRecord, error) {
	rows, err := r.q.ActivePasskeys(ctx, sqlgen.ActivePasskeysParams{
		InstallationID: postgresID(r.owner.installation), UserID: postgresID(work.ID(subject)),
	})
	if err != nil {
		return nil, databaseError("could not load passkeys", err)
	}
	keys := make([]identity.PasskeyRecord, len(rows))
	for i, row := range rows {
		keys[i] = identity.PasskeyRecord{
			PasskeyInfo: identity.PasskeyInfo{ID: row.ID.Bytes, Label: row.Label,
				CreatedAt: row.CreatedAt.Time, LastUsedAt: row.LastUsedAt.Time},
			Credential: row.Credential,
		}
	}
	return keys, nil
}

func (r *identityRows) AdvancePasskeys(ctx context.Context, subject model.SubjectID, next work.Generation, revoke work.ID, expected int) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	count, err := r.q.AdvancePasskeys(ctx, sqlgen.AdvancePasskeysParams{
		InstallationID: postgresID(r.owner.installation), UserID: postgresID(work.ID(subject)),
		NextGeneration: signedStepGeneration(uint64(next)), RevokeID: postgresID(revoke),
	})
	if err != nil {
		return databaseError("could not advance passkey generation", err)
	}
	if count != int64(expected) {
		return errcode.AUTH003
	}
	return nil
}

func (r *identityRows) InsertPasskey(ctx context.Context, subject model.SubjectID, next work.Generation, row identity.PasskeyRecord, digest work.Digest) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	count, err := r.q.InsertPasskey(ctx, sqlgen.InsertPasskeyParams{
		InstallationID: postgresID(r.owner.installation), UserID: postgresID(work.ID(subject)),
		NextGeneration: signedStepGeneration(uint64(next)), ID: postgresID(row.ID),
		Label: row.Label, Credential: row.Credential, CredentialHash: digest[:],
	})
	if err != nil {
		return databaseError("could not register passkey", err)
	}
	if count != 1 {
		return errcode.AUTH003
	}
	return nil
}

func (r *identityRows) UsePasskey(ctx context.Context, subject model.SubjectID, id work.ID, credential []byte) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	return requireWrite(r.q.UsePasskey(ctx, sqlgen.UsePasskeyParams{
		ID: postgresID(id), UserID: postgresID(work.ID(subject)), Credential: credential,
	}))
}

func (r *identityRows) CompletePasskeyRegistration(ctx context.Context, id model.ChallengeID, session work.ID) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	return requireWrite(r.q.CompletePasskeyRegistration(ctx, sqlgen.CompletePasskeyRegistrationParams{
		ID: postgresID(work.ID(id)), SessionID: postgresID(session),
	}))
}
