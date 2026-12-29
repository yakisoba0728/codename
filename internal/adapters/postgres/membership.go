package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func validMembershipChange(c ports.MembershipChange) bool {
	actor := work.ID(c.Scope.Subject().ID())
	target := c.Intent.Resource.Resource.ID
	if !c.Scope.Valid() || c.Scope.Kind() != work.ScopeOrganization || c.Scope.Subject().Kind() != model.SubjectHuman ||
		c.Scope.Ref() != c.Intent.Resource.Scope || target == (work.ID{}) || c.Intent.Digest == (work.Digest{}) ||
		c.IdempotencyKey == "" || c.BaseGeneration < 1 {
		return false
	}
	invitation := c.Invitation != (work.ID{}) && c.Project != (work.ID{}) && c.TokenMAC != (work.Digest{})
	switch string(c.Intent.Action) {
	case "createMemberInvitation":
		return invitation && c.User != actor && target == c.User
	case "acceptMemberInvitation":
		return invitation && c.User == actor && target == c.Invitation
	case "revokeMemberInvitation":
		return target == c.Invitation
	case "revokeMember":
		return target == c.User && c.User != actor
	default:
		return false
	}
}

func (s *IdentityStore) ChangeMembership(ctx context.Context, c ports.MembershipChange,
	verify func(context.Context, ports.TenantTx) error) (result ports.MembershipDecision, err error) {
	if verify == nil || !validMembershipChange(c) {
		return result, errcode.AUTH002
	}
	if c.Intent.Action != "createMemberInvitation" && c.BaseGeneration != 1 {
		return result, errcode.PLAN003
	}
	encoded, err := json.Marshal(c.Intent)
	if err != nil {
		return result, err
	}
	fingerprint := sha256.Sum256(encoded)
	err = s.InTenantTx(ctx, c.Scope, ports.ReadWrite, func(ctx context.Context, transaction ports.TenantTx) error {
		tx := transaction.(*tenantTx)
		boundary, err := tx.membershipAuthority(ctx, c.Intent.Action)
		if err != nil {
			return err
		}
		action := string(c.Intent.Action)
		previous, err := s.FindTokenReplay(ctx, tx, action, c.IdempotencyKey, fingerprint)
		if err != nil {
			return err
		}
		if previous != (work.ID{}) {
			result, err = tx.membershipReplay(ctx, c.Intent.Action, previous)
			return err
		}
		if err := verify(ctx, transaction); err != nil {
			return err
		}
		result, err = tx.applyMembership(ctx, c, boundary)
		if err != nil {
			return err
		}
		id := result.Invitation.ID
		if id == (work.ID{}) {
			id = result.Member.User
		}
		if err := s.RecordTokenReplay(ctx, tx, action, c.IdempotencyKey, fingerprint, id); err != nil {
			return err
		}
		return s.AppendInTx(ctx, tx, ports.AuditRecord{Action: c.Intent.Action, RequestID: ports.RequestIDFromContext(ctx), SubjectID: c.Scope.Subject().ID()})
	})
	if err != nil {
		return ports.MembershipDecision{}, err
	}
	return result, nil
}

// Revocations can replay immutable tombstone metadata. Issuance cannot
// re-disclose a credential and acceptance closes the original session.
func (tx *tenantTx) membershipReplay(ctx context.Context, action model.Action, id work.ID) (ports.MembershipDecision, error) {
	switch string(action) {
	case "revokeMember":
		row, err := tx.queries.ReadRevokedProjectMember(ctx, sqlgen.ReadRevokedProjectMemberParams{OrgID: tx.org(), UserID: postgresID(id)})
		if err != nil {
			return ports.MembershipDecision{}, requiredLookupError(err)
		}
		return ports.MembershipDecision{Member: ports.Member{User: id, Role: "member", Project: row.ProjectID.Bytes, RevokedAt: row.RevokedAt.Time}}, nil
	case "revokeMemberInvitation":
		row, err := tx.queries.ReadRevokedMemberInvitation(ctx, sqlgen.ReadRevokedMemberInvitationParams{OrgID: tx.org(), ID: postgresID(id)})
		if err != nil {
			return ports.MembershipDecision{}, requiredLookupError(err)
		}
		return ports.MembershipDecision{Invitation: ports.MemberInvitation{ID: id, User: row.UserID.Bytes, Project: row.ProjectID.Bytes,
			CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time, Phase: "Revoked"}}, nil
	default:
		return ports.MembershipDecision{}, errcode.AUTH005
	}
}

func (tx *tenantTx) membershipAuthority(ctx context.Context, action model.Action) (sqlgen.LockMembershipBoundaryRow, error) {
	boundary, err := tx.queries.LockMembershipBoundary(ctx, sqlgen.LockMembershipBoundaryParams{
		InstallationID: postgresID(tx.session.scope.Ref().InstallationID), OrgID: tx.org(),
	})
	if err != nil {
		return boundary, requiredLookupError(err)
	}
	if boundary.IssuanceLocked && (action == "createMemberInvitation" || action == "acceptMemberInvitation") {
		return boundary, errcode.AUTH002
	}
	if err := tx.checkMemberSession(ctx); err != nil {
		return boundary, err
	}
	if action != "acceptMemberInvitation" {
		return boundary, tx.lockMembershipAdmin(ctx, postgresID(work.ID(tx.session.PrincipalID())))
	}
	return boundary, nil
}

func (tx *tenantTx) lockMembershipAdmin(ctx context.Context, user pgtype.UUID) error {
	rows := &planRows{tenantTx: tx}
	return rows.lockMember(ctx, user)
}

func (tx *tenantTx) applyMembership(ctx context.Context, c ports.MembershipChange, boundary sqlgen.LockMembershipBoundaryRow) (result ports.MembershipDecision, err error) {
	switch string(c.Intent.Action) {
	case "createMemberInvitation":
		result.Invitation, err = tx.issueInvitation(ctx, c, boundary)
	case "acceptMemberInvitation":
		result.Member, err = tx.acceptInvitation(ctx, c, boundary)
	case "revokeMemberInvitation":
		result.Invitation, err = tx.cancelInvitation(ctx, c.Invitation)
	case "revokeMember":
		result.Member, err = tx.revokeMember(ctx, c.User)
	default:
		err = errcode.AUTH002
	}
	return result, err
}

// Scope a credential-generation read or session revocation to the affected
// account. Restore the authenticated actor before grants, audit and replay.
func (tx *tenantTx) withMemberSubject(ctx context.Context, user pgtype.UUID, fn func() error) error {
	actor := postgresID(work.ID(tx.session.PrincipalID()))
	if user == actor {
		return fn()
	}
	if err := tx.queries.BindIdentitySubject(ctx, user); err != nil {
		return lookupError(err)
	}
	err := fn()
	restore := tx.queries.BindIdentitySubject(ctx, actor)
	if restore != nil {
		return errors.Join(err, lookupError(restore))
	}
	return err
}

func (tx *tenantTx) memberGeneration(ctx context.Context, user pgtype.UUID) (generation int64, err error) {
	err = tx.withMemberSubject(ctx, user, func() error {
		value, err := tx.queries.LockMemberUser(ctx, sqlgen.LockMemberUserParams{
			InstallationID: postgresID(tx.session.scope.Ref().InstallationID), ID: user,
		})
		generation = value
		return requiredLookupError(err)
	})
	return generation, err
}

func (tx *tenantTx) checkInvitationTarget(ctx context.Context, c ports.MembershipChange, generation int64) error {
	existing, err := tx.queries.MembershipKeyExists(ctx, sqlgen.MembershipKeyExistsParams{OrgID: tx.org(), UserID: postgresID(c.User)})
	if err != nil {
		return lookupError(err)
	}
	if existing {
		return errcode.AUTH002
	}
	current, err := tx.queries.InvitationProjectGeneration(ctx, sqlgen.InvitationProjectGenerationParams{OrgID: tx.org(), ID: postgresID(c.Project)})
	if err != nil {
		return requiredLookupError(err)
	}
	if current != generation {
		return errcode.PLAN003
	}
	return nil
}

func (tx *tenantTx) issueInvitation(ctx context.Context, c ports.MembershipChange, boundary sqlgen.LockMembershipBoundaryRow) (ports.MemberInvitation, error) {
	if err := tx.checkInvitationTarget(ctx, c, c.BaseGeneration); err != nil {
		return ports.MemberInvitation{}, err
	}
	issuer, user := postgresID(work.ID(tx.session.PrincipalID())), postgresID(c.User)
	issuerGeneration, err := tx.memberGeneration(ctx, issuer)
	if err != nil {
		return ports.MemberInvitation{}, err
	}
	userGeneration, err := tx.memberGeneration(ctx, user)
	if err != nil {
		return ports.MemberInvitation{}, err
	}
	if err := tx.queries.ExpireMemberInvitations(ctx, sqlgen.ExpireMemberInvitationsParams{OrgID: tx.org(), UserID: user}); err != nil {
		return ports.MemberInvitation{}, lookupError(err)
	}
	row, err := tx.queries.InsertMemberInvitation(ctx, sqlgen.InsertMemberInvitationParams{
		OrgID: tx.org(), ID: postgresID(c.Invitation), UserID: user, ProjectID: postgresID(c.Project), IssuerID: issuer, TokenMac: c.TokenMAC[:],
		TrustGeneration: boundary.ITrustGeneration, PolicyGeneration: boundary.OPolicyGeneration, ProjectGeneration: c.BaseGeneration,
		UserGeneration: userGeneration, IssuerGeneration: issuerGeneration,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.MemberInvitation{}, errcode.PLAN003
	}
	if err != nil {
		return ports.MemberInvitation{}, lookupError(err)
	}
	return ports.MemberInvitation{ID: c.Invitation, User: c.User, Project: c.Project, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time, Phase: "Pending"}, nil
}

func (tx *tenantTx) checkInvitation(ctx context.Context, c ports.MembershipChange, boundary sqlgen.LockMembershipBoundaryRow) error {
	v, err := tx.queries.LockPendingMemberInvitation(ctx, sqlgen.LockPendingMemberInvitationParams{
		OrgID: tx.org(), ID: postgresID(c.Invitation), UserID: postgresID(c.User), ProjectID: postgresID(c.Project),
	})
	if err != nil {
		return requiredLookupError(err)
	}
	if !hmac.Equal(v.TokenMac, c.TokenMAC[:]) || v.TrustGeneration != boundary.ITrustGeneration || v.PolicyGeneration != boundary.OPolicyGeneration {
		return errcode.AUTH002
	}
	if err := tx.lockMembershipAdmin(ctx, v.IssuerID); err != nil {
		return err
	}
	issuer, err := tx.memberGeneration(ctx, v.IssuerID)
	if err != nil {
		return err
	}
	recipient, err := tx.memberGeneration(ctx, v.UserID)
	if err != nil {
		return err
	}
	if issuer != v.IssuerGeneration || recipient != v.UserGeneration {
		return errcode.AUTH002
	}
	return tx.checkInvitationTarget(ctx, c, v.ProjectGeneration)
}

func membershipWrite(count int64, err error) error {
	if err != nil {
		return lookupError(err)
	}
	if count != 1 {
		return errcode.PLAN003
	}
	return nil
}

func (tx *tenantTx) acceptInvitation(ctx context.Context, c ports.MembershipChange, boundary sqlgen.LockMembershipBoundaryRow) (ports.Member, error) {
	if err := tx.checkInvitation(ctx, c, boundary); err != nil {
		return ports.Member{}, err
	}
	user := postgresID(c.User)
	if err := membershipWrite(tx.queries.AcceptMemberInvitation(ctx, sqlgen.AcceptMemberInvitationParams{
		OrgID: tx.org(), ID: postgresID(c.Invitation), UserID: user,
	})); err != nil {
		return ports.Member{}, err
	}
	if err := membershipWrite(tx.queries.InsertProjectMember(ctx, sqlgen.InsertProjectMemberParams{OrgID: tx.org(), UserID: user})); err != nil {
		return ports.Member{}, err
	}
	if err := membershipWrite(tx.queries.InsertMemberReadGrant(ctx, sqlgen.InsertMemberReadGrantParams{
		OrgID: tx.org(), UserID: user, ProjectID: postgresID(c.Project),
	})); err != nil {
		return ports.Member{}, err
	}
	if err := tx.endMemberAccess(ctx, user); err != nil {
		return ports.Member{}, err
	}
	return ports.Member{User: c.User, Project: c.Project, Role: "member"}, nil
}

func (tx *tenantTx) cancelInvitation(ctx context.Context, id work.ID) (ports.MemberInvitation, error) {
	row, err := tx.queries.RevokeMemberInvitation(ctx, sqlgen.RevokeMemberInvitationParams{OrgID: tx.org(), ID: postgresID(id)})
	if err != nil {
		return ports.MemberInvitation{}, requiredLookupError(err)
	}
	return ports.MemberInvitation{ID: id, User: row.UserID.Bytes, Project: row.ProjectID.Bytes, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time, Phase: "Revoked"}, nil
}

func (tx *tenantTx) revokeMember(ctx context.Context, id work.ID) (ports.Member, error) {
	user := postgresID(id)
	project, err := tx.readerProject(ctx, user)
	if err != nil {
		return ports.Member{}, err
	}
	if err := membershipWrite(tx.queries.RevokeMemberReadGrant(ctx, sqlgen.RevokeMemberReadGrantParams{
		OrgID: tx.org(), UserID: user, ProjectID: postgresID(project),
	})); err != nil {
		return ports.Member{}, err
	}
	revoked, err := tx.queries.RevokeProjectMember(ctx, sqlgen.RevokeProjectMemberParams{OrgID: tx.org(), UserID: user})
	if err != nil {
		return ports.Member{}, requiredLookupError(err)
	}
	if err := tx.endMemberAccess(ctx, user); err != nil {
		return ports.Member{}, err
	}
	return ports.Member{User: id, Project: project, Role: "member", RevokedAt: revoked.Time}, nil
}

func (tx *tenantTx) endMemberAccess(ctx context.Context, user pgtype.UUID) error {
	if err := tx.withMemberSubject(ctx, user, func() error { return lookupError(tx.queries.EndMemberSessions(ctx, user)) }); err != nil {
		return err
	}
	return lookupError(tx.queries.RevokeMemberTokens(ctx, sqlgen.RevokeMemberTokensParams{OrgID: tx.org(), IssuedBy: user}))
}
