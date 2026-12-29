package postgres

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func (r *identityRows) OIDCPolicy(ctx context.Context, changing bool) (identity.OIDCPolicy, error) {
	if r.owner.store.role != API || r.tenant != nil {
		return identity.OIDCPolicy{}, errcode.AUTH002
	}
	installation := postgresID(r.owner.installation)
	// Acquire the generation lock before the join. Under READ COMMITTED a
	// waiter must read the new settings and links in a fresh statement.
	if changing {
		if err := r.q.LockOIDCChange(ctx, installation); err != nil {
			return identity.OIDCPolicy{}, requiredLookupError(err)
		}
	} else if _, err := r.q.LockTrustGeneration(ctx, installation); err != nil {
		return identity.OIDCPolicy{}, requiredLookupError(err)
	}
	p, err := r.q.LockOIDCPolicy(ctx, installation)
	return identity.OIDCPolicy{Generation: p.Generation, Origin: p.ManagementOrigin, Profile: p.AccessProfile,
		Issuer: p.Issuer, ClientID: p.ClientID, SealedSecret: p.ClientSecretCiphertext, EmergencyAdmin: p.EmergencyAdmin.Bytes,
		PasswordDisabled: p.PasswordDisabled, Current: p.CurrentPolicy}, requiredLookupError(err)
}

func (r *identityRows) OIDCMember(ctx context.Context, user model.SubjectID) (bool, error) {
	org, err := r.q.OwnerOrganization(ctx, postgresID(r.owner.installation))
	if err != nil {
		return false, lookupError(err)
	}
	if err := r.q.BindIdentityOrganization(ctx, org); err != nil {
		return false, lookupError(err)
	}
	role, err := r.q.LockOrganizationMembership(ctx, sqlgen.LockOrganizationMembershipParams{OrgID: org, UserID: postgresID(work.ID(user))})
	return role != "", lookupError(err)
}

func (r *identityRows) OIDCLinks(ctx context.Context) ([]identity.OIDCLink, error) {
	items, err := r.q.ListOIDCLinks(ctx, postgresID(r.owner.installation))
	if err != nil {
		return nil, lookupError(err)
	}
	links := make([]identity.OIDCLink, len(items))
	for i, item := range items {
		links[i] = identity.OIDCLink{ID: item.ID.Bytes, UserID: item.UserID.Bytes, SubjectMAC: digestValue(item.SubjectMac), Linked: item.Linked}
	}
	return links, nil
}

func (r *identityRows) OIDCSubject(ctx context.Context, mac work.Digest) (identity.OIDCLink, error) {
	row, err := r.q.OIDCLinkBySubject(ctx, sqlgen.OIDCLinkBySubjectParams{InstallationID: postgresID(r.owner.installation), SubjectMac: mac[:]})
	return identity.OIDCLink{ID: row.ID.Bytes, UserID: row.UserID.Bytes, SubjectMAC: mac, Linked: row.Linked}, lookupError(err)
}

func (r *identityRows) LockOIDCLink(ctx context.Context, user model.SubjectID) (identity.OIDCLink, error) {
	row, err := r.q.LockOIDCLink(ctx, sqlgen.LockOIDCLinkParams{InstallationID: postgresID(r.owner.installation), UserID: postgresID(work.ID(user))})
	return identity.OIDCLink{ID: row.ID.Bytes, UserID: user, Linked: row.Linked}, lookupError(err)
}

func (r *identityRows) ConfirmOIDCLink(ctx context.Context, id work.ID) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	return requireWrite(r.q.ConfirmOIDCLink(ctx, sqlgen.ConfirmOIDCLinkParams{InstallationID: postgresID(r.owner.installation), ID: postgresID(id)}))
}

func (r *identityRows) ReplaceOIDC(ctx context.Context, p identity.OIDCPolicy, links []identity.OIDCLink) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	installation := postgresID(r.owner.installation)
	if err := requireWrite(r.q.AdvanceLoginGeneration(ctx, sqlgen.AdvanceLoginGenerationParams{ID: installation, Generation: p.Generation})); err != nil {
		return err
	}
	// The cascade invalidates pending callbacks and replaces every subject
	// binding. Any retained link has been resolved against the locked old set.
	if err := r.q.DeleteOIDCSettings(ctx, installation); err != nil {
		return databaseError("could not retire OIDC settings", err)
	}
	if p.Issuer == "" {
		return nil
	}
	if err := requireWrite(r.q.InsertOIDCSettings(ctx, sqlgen.InsertOIDCSettingsParams{
		InstallationID: installation, Issuer: p.Issuer, ClientID: p.ClientID, ClientSecretCiphertext: p.SealedSecret,
		EmergencyAdmin: postgresID(work.ID(p.EmergencyAdmin)), PasswordDisabled: p.PasswordDisabled,
	})); err != nil {
		return err
	}
	for _, link := range links {
		if err := r.q.InsertOIDCLink(ctx, sqlgen.InsertOIDCLinkParams{InstallationID: installation, ID: postgresID(link.ID),
			UserID: postgresID(work.ID(link.UserID)), SubjectMac: link.SubjectMAC[:], Linked: link.Linked}); err != nil {
			return databaseError("could not store OIDC mapping", err)
		}
	}
	return nil
}

func (r *identityRows) SaveOIDCState(ctx context.Context, state identity.OIDCState, now time.Time) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	installation := postgresID(r.owner.installation)
	if err := r.q.PruneOIDCStates(ctx, sqlgen.PruneOIDCStatesParams{InstallationID: installation, At: timestamp(now)}); err != nil {
		return databaseError("could not expire OIDC state", err)
	}
	return databaseError("could not store OIDC state", r.q.InsertOIDCState(ctx, sqlgen.InsertOIDCStateParams{
		InstallationID: installation, StateMac: state.StateMAC[:], BrowserMac: state.BrowserMAC[:], ExpiresAt: timestamp(state.ExpiresAt),
	}))
}

func (r *identityRows) TakeOIDCState(ctx context.Context, state identity.OIDCState, now time.Time) (time.Time, error) {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return time.Time{}, err
	}
	expires, err := r.q.TakeOIDCState(ctx, sqlgen.TakeOIDCStateParams{
		InstallationID: postgresID(r.owner.installation), StateMac: state.StateMAC[:], BrowserMac: state.BrowserMAC[:], At: timestamp(now),
	})
	return expires.Time, lookupError(err)
}

func (r *identityRows) EmergencyNotice(ctx context.Context, id work.ID, user model.SubjectID) error {
	if err := requireUpgradeWrites(ctx, r.q, r.owner.installation); err != nil {
		return err
	}
	return databaseError("could not store emergency notice", r.q.InsertEmergencyNotice(ctx, sqlgen.InsertEmergencyNoticeParams{
		InstallationID: postgresID(r.owner.installation), ID: postgresID(id), UserID: postgresID(work.ID(user)),
	}))
}

func (r *identityRows) LatestEmergencyNotice(ctx context.Context) (time.Time, error) {
	row, err := r.q.LatestEmergencyNotice(ctx, postgresID(r.owner.installation))
	return row.Time, lookupError(err)
}
