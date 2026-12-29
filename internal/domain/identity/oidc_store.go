package identity

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

// OIDCRows shares the identity transaction. An exclusive policy read must
// precede a change, all other reads hold a shared lock through commit.
type OIDCRows interface {
	OIDCPolicy(context.Context, bool) (OIDCPolicy, error)
	OIDCMember(context.Context, model.SubjectID) (bool, error)
	OIDCLinks(context.Context) ([]OIDCLink, error)
	OIDCSubject(context.Context, work.Digest) (OIDCLink, error)
	LockOIDCLink(context.Context, model.SubjectID) (OIDCLink, error)
	ConfirmOIDCLink(context.Context, work.ID) error
	ReplaceOIDC(context.Context, OIDCPolicy, []OIDCLink) error
	SaveOIDCState(context.Context, OIDCState, time.Time) error
	TakeOIDCState(context.Context, OIDCState, time.Time) (time.Time, error)
	EmergencyNotice(context.Context, work.ID, model.SubjectID) error
	LatestEmergencyNotice(context.Context) (time.Time, error)
}

type OIDCPolicy struct {
	Generation                int64
	Origin, Profile           string
	Issuer, ClientID          string
	SealedSecret              []byte
	EmergencyAdmin            model.SubjectID
	PasswordDisabled, Current bool
}

type OIDCState struct {
	StateMAC, BrowserMAC work.Digest
	ExpiresAt            time.Time
}

type OIDCLink struct {
	ID         work.ID
	UserID     model.SubjectID
	SubjectMAC work.Digest
	Linked     bool
}
