package ports

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Project membership is a single, immutable read grant. Admins have no
// project grant. A removal is a tombstone, not an invitation to reassign it.
type Member struct {
	User, Project work.ID
	Role          string
	RevokedAt     time.Time
}

type MemberInvitation struct {
	ID, User, Project    work.ID
	CreatedAt, ExpiresAt time.Time
	Phase                string
}

type MembershipChange struct {
	Scope                     model.TenantScope
	Intent                    ActionIntent
	IdempotencyKey            string
	BaseGeneration            int64
	Invitation, User, Project work.ID
	TokenMAC                  work.Digest
}

type MembershipDecision struct {
	Member     Member
	Invitation MemberInvitation
}

type MembershipDirectory interface {
	ChangeMembership(context.Context, MembershipChange, func(context.Context, TenantTx) error) (MembershipDecision, error)
	Members(context.Context, model.TenantScope, work.ID, int32) ([]Member, error)
	Invitations(context.Context, model.TenantScope, work.ID, int32) ([]MemberInvitation, error)
	InvitationRecipient(context.Context, model.TenantScope, work.ID) error
}

// A project reader never receives the unrestricted HierarchyReader capability.
// The grant and the requested hierarchy are read under the same snapshot.
type ProjectReader interface {
	ReaderOrganizations(context.Context, Principal) ([]work.ID, error)
	HasReaderGrant(context.Context, model.TenantScope) error
	ReadMemberHierarchy(context.Context, Principal, model.Action, HierarchyQuery) ([]HierarchyRecord, error)
}
