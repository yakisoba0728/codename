package postgres

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/domain/policy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	_ ports.MembershipDirectory = (*IdentityStore)(nil)
	_ ports.ProjectReader       = (*IdentityStore)(nil)
)

func (s *IdentityStore) memberRead(ctx context.Context, scope model.TenantScope, admin bool, read func(*tenantTx) error) error {
	if !scope.Valid() || scope.Ref().InstallationID != s.installation || scope.Kind() != work.ScopeOrganization ||
		scope.Subject().Kind() != model.SubjectHuman || s.store.role != API {
		return errcode.AUTH002
	}
	// Take a single snapshot for authority, revocation status and every row
	// returned, including the separate app placement and service lookups.
	opts := pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}
	return s.store.inScopedTx(ctx, scope, opts, false, func(ctx context.Context, transaction ports.TenantTx) error {
		tx := transaction.(*tenantTx)
		if err := tx.checkMemberSession(ctx); err != nil {
			return err
		}
		if admin {
			_, err := tx.queries.AuthorizedOrganization(ctx, sqlgen.AuthorizedOrganizationParams{
				InstallationID: postgresID(s.installation), ID: tx.org(), UserID: postgresID(work.ID(scope.Subject().ID())),
			})
			if err != nil {
				return requiredLookupError(err)
			}
		}
		return read(tx)
	})
}

func (tx *tenantTx) checkMemberSession(ctx context.Context) error {
	session := boundHumanSession(ctx)
	if session.ID == (work.ID{}) || session.Subject != tx.session.PrincipalID() || !session.ExpiresAt.After(time.Now()) {
		return errcode.AUTH001
	}
	live, err := tx.queries.CheckMemberSession(ctx, sqlgen.CheckMemberSessionParams{
		InstallationID: postgresID(tx.session.scope.Ref().InstallationID), OrgID: tx.org(),
		UserID: postgresID(work.ID(session.Subject)), SessionID: postgresID(session.ID),
	})
	if err != nil {
		return lookupError(err)
	}
	if !live {
		return errcode.AUTH002
	}
	return nil
}

func (s *IdentityStore) InvitationRecipient(ctx context.Context, scope model.TenantScope, invitation work.ID) error {
	return s.memberRead(ctx, scope, false, func(tx *tenantTx) error {
		ok, err := tx.queries.IsInvitationRecipient(ctx, sqlgen.IsInvitationRecipientParams{
			OrgID: tx.org(), UserID: postgresID(work.ID(scope.Subject().ID())), InvitationID: postgresID(invitation),
		})
		if err != nil {
			return lookupError(err)
		}
		if !ok {
			return errcode.AUTH002
		}
		return nil
	})
}

func (s *IdentityStore) Members(ctx context.Context, scope model.TenantScope, after work.ID, limit int32) (result []ports.Member, err error) {
	err = s.memberRead(ctx, scope, true, func(tx *tenantTx) error {
		rows, err := tx.queries.ListOrganizationMembers(ctx, sqlgen.ListOrganizationMembersParams{OrgID: tx.org(), AfterID: postgresID(after), PageLimit: limit})
		if err != nil {
			return lookupError(err)
		}
		for _, r := range rows {
			result = append(result, ports.Member{User: r.UserID.Bytes, Role: r.Role, Project: r.ProjectID.Bytes, RevokedAt: r.RevokedAt.Time})
		}
		return nil
	})
	return result, err
}

func (s *IdentityStore) Invitations(ctx context.Context, scope model.TenantScope, after work.ID, limit int32) (result []ports.MemberInvitation, err error) {
	err = s.memberRead(ctx, scope, true, func(tx *tenantTx) error {
		rows, err := tx.queries.ListMemberInvitations(ctx, sqlgen.ListMemberInvitationsParams{OrgID: tx.org(), AfterID: postgresID(after), PageLimit: limit})
		if err != nil {
			return lookupError(err)
		}
		for _, r := range rows {
			result = append(result, ports.MemberInvitation{ID: r.ID.Bytes, User: r.UserID.Bytes, Project: r.ProjectID.Bytes,
				CreatedAt: r.CreatedAt.Time, ExpiresAt: r.ExpiresAt.Time, Phase: r.Phase})
		}
		return nil
	})
	return result, err
}

func (s *IdentityStore) ReaderOrganizations(ctx context.Context, principal ports.Principal) (result []work.ID, err error) {
	if principal.Kind() != model.SubjectHuman || principal.ID() != boundHumanSession(ctx).Subject {
		return nil, errcode.AUTH002
	}
	err = s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(rows *identityRows) error {
		id := postgresID(work.ID(principal.ID()))
		if err := rows.q.BindIdentitySubject(ctx, id); err != nil {
			return lookupError(err)
		}
		orgs, err := rows.q.ListReaderOrganizations(ctx, id)
		for _, org := range orgs {
			result = append(result, org.Bytes)
		}
		return lookupError(err)
	})
	return result, err
}

func (tx *tenantTx) readerProject(ctx context.Context, user pgtype.UUID) (work.ID, error) {
	grants, err := tx.queries.ActiveReaderProjects(ctx, sqlgen.ActiveReaderProjectsParams{OrgID: tx.org(), UserID: user})
	if err != nil {
		return work.ID{}, lookupError(err)
	}
	if len(grants) != 1 || !grants[0].Valid {
		return work.ID{}, errcode.AUTH002
	}
	return grants[0].Bytes, nil
}

func (s *IdentityStore) HasReaderGrant(ctx context.Context, scope model.TenantScope) error {
	return s.memberRead(ctx, scope, false, func(tx *tenantTx) error {
		_, err := tx.readerProject(ctx, postgresID(work.ID(scope.Subject().ID())))
		return err
	})
}

func (s *IdentityStore) ReadMemberHierarchy(ctx context.Context, principal ports.Principal, action model.Action, input ports.HierarchyQuery) (result []ports.HierarchyRecord, err error) {
	ref := input.Scope
	scope, err := model.NewTenantScope(principal, work.ScopeOrganization, model.ScopeRef{InstallationID: ref.InstallationID, OrganizationID: ref.OrganizationID})
	if err != nil {
		return nil, errcode.AUTH002
	}
	err = s.memberRead(ctx, scope, false, func(tx *tenantTx) error {
		project, err := tx.readerProject(ctx, postgresID(work.ID(principal.ID())))
		if err != nil {
			return err
		}
		query, err := restrictProjectRead(action, input, project)
		if err != nil {
			return err
		}
		if err := checkHierarchyParent(ctx, tx.queries, query.Scope); err != nil {
			return err
		}
		result, err = readHierarchy(ctx, tx.queries, query)
		if err == nil && query.Kind == "Organization" {
			for i := range result {
				result[i].MembershipRole, result[i].ReadProject = "member", project
			}
		}
		if err == nil && input.ID != (work.ID{}) && len(result) == 0 {
			return errcode.RES001
		}
		return err
	})
	return result, err
}

func restrictProjectRead(action model.Action, input ports.HierarchyQuery, project work.ID) (ports.HierarchyQuery, error) {
	ref := input.Scope
	if project == (work.ID{}) || input.Kind == "" || input.Kind != policy.ProjectReaderKind(action) {
		return ports.HierarchyQuery{}, errcode.AUTH002
	}
	switch input.Kind {
	case "Organization":
		if input.ID != (work.ID{}) && input.ID != ref.OrganizationID {
			return ports.HierarchyQuery{}, errcode.AUTH002
		}
	case "Project":
		if input.ID != (work.ID{}) && input.ID != project {
			return ports.HierarchyQuery{}, errcode.AUTH002
		}
		input.ID = project
	case "Environment", "Application":
		if ref.ProjectID != project {
			return ports.HierarchyQuery{}, errcode.AUTH002
		}
	default:
		return ports.HierarchyQuery{}, errcode.AUTH002
	}
	return input, nil
}
