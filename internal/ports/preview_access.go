package ports

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

type PreviewAccessQuery struct {
	Scope   model.TenantScope
	Edge    previewaccess.Scope
	Project work.ID
}

type PreviewLink struct {
	ID      work.ID
	Expires time.Time
}

type PreviewAccessTarget struct {
	Candidate previewaccess.Candidate
	Links     []PreviewLink
}

type PreviewAccessStatus struct {
	CanShare bool
	Targets  []PreviewAccessTarget
}

type PreviewAccessChange struct {
	PreviewAccessQuery
	Intent         ActionIntent
	IdempotencyKey string
	Number         int
	Generation     int64
	Head           string
	Link           work.ID
	TTL            time.Duration
}

type PreviewAccessDecision struct {
	Ticket    previewaccess.Ticket
	RevokedAt time.Time
}

type PreviewDirectory interface {
	PreviewAccess(context.Context, PreviewAccessQuery) (PreviewAccessStatus, error)
	ChangePreviewAccess(context.Context, PreviewAccessChange, func(context.Context, TenantTx) error) (PreviewAccessDecision, error)
	WithdrawUnissuedPreview(context.Context, PreviewAccessQuery, work.ID) error
}
