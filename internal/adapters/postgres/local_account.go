package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/identity"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// This path never calls CreateOwner or marks the installation bootstrapped.
// A duplicate account or ID must abort the entire ceremony, never update it.
func (r *identityRows) CreateLocalAccount(ctx context.Context, admin model.SubjectID, user identity.User, codes []work.Digest) error {
	if r.tenant != nil || r.owner.store.role != API || admin == user.ID || user.Disabled || user.CredentialGeneration != 1 || user.LastTOTPStep == 0 || len(codes) != 10 {
		return errcode.AUTH002
	}
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	installation := postgresID(r.owner.installation)
	org, err := r.q.OwnerOrganization(ctx, installation)
	if err != nil {
		return requiredLookupError(err)
	}
	if err := r.q.BindIdentityOrganization(ctx, org); err != nil {
		return lookupError(err)
	}
	boundary, err := r.q.LockMembershipBoundary(ctx, sqlgen.LockMembershipBoundaryParams{OrgID: org, InstallationID: installation})
	if err != nil {
		return requiredLookupError(err)
	}
	if boundary.IssuanceLocked {
		return errcode.AUTH002
	}
	role, err := r.q.LockOrganizationMembership(ctx, sqlgen.LockOrganizationMembershipParams{OrgID: org, UserID: postgresID(work.ID(admin))})
	if err != nil {
		return requiredLookupError(err)
	}
	if role != "admin" {
		return errcode.AUTH002
	}
	subject := postgresID(work.ID(user.ID))
	if err := r.q.BindIdentitySubject(ctx, subject); err != nil {
		return lookupError(err)
	}
	if err := r.q.InsertIdentityUser(ctx, sqlgen.InsertIdentityUserParams{
		ID: subject, InstallationID: installation, AccountName: user.Account, PasswordPhc: user.PasswordPHC,
		MfaCiphertext: user.TOTPCiphertext, CredentialGeneration: 1, LastTotpStep: signedStepGeneration(user.LastTOTPStep),
	}); err != nil {
		return databaseError("could not create local account", err)
	}
	for _, code := range codes {
		if err := r.q.InsertRecoveryCode(ctx, sqlgen.InsertRecoveryCodeParams{UserID: subject, CodeMac: code[:]}); err != nil {
			return databaseError("could not create recovery code", err)
		}
	}
	return nil
}
