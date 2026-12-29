package identity_test

import (
	"context"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

type oidcRows struct {
	policy                identity.OIDCPolicy
	links                 []identity.OIDCLink
	pending               map[work.Digest]identity.OIDCState
	notMember, failNotice bool
	notices               int
}

func (r *rows) OIDCPolicy(context.Context, bool) (identity.OIDCPolicy, error) {
	if r.policy.Generation == 0 {
		return identity.OIDCPolicy{Generation: 1, Origin: r.passkeyOrigin, Profile: "lan"}, nil
	}
	return r.policy, nil
}

func (r *rows) OIDCMember(_ context.Context, id model.SubjectID) (bool, error) {
	return r.user.ID == id && !r.notMember, nil
}
func (r *rows) OIDCLinks(context.Context) ([]identity.OIDCLink, error) {
	return slices.Clone(r.links), nil
}
func (r *rows) OIDCSubject(_ context.Context, mac work.Digest) (identity.OIDCLink, error) {
	for _, link := range r.links {
		if link.SubjectMAC == mac {
			return link, nil
		}
	}
	return identity.OIDCLink{}, nil
}
func (r *rows) LockOIDCLink(_ context.Context, id model.SubjectID) (identity.OIDCLink, error) {
	for _, link := range r.links {
		if link.UserID == id {
			return link, nil
		}
	}
	return identity.OIDCLink{}, nil
}
func (r *rows) ConfirmOIDCLink(_ context.Context, id work.ID) error {
	for i := range r.links {
		if r.links[i].ID == id {
			r.links[i].Linked = true
			return nil
		}
	}
	return errcode.AUTH001
}

func (r *rows) ReplaceOIDC(_ context.Context, p identity.OIDCPolicy, links []identity.OIDCLink) error {
	p.Generation++
	p.Profile, p.Origin, p.Current = "lan", r.passkeyOrigin, p.Issuer != ""
	r.policy, r.links = p, links
	r.pending = make(map[work.Digest]identity.OIDCState)
	clear(r.sessions)
	clear(r.logins)
	return nil
}

func (r *rows) SaveOIDCState(_ context.Context, state identity.OIDCState, _ time.Time) error {
	r.pending[state.StateMAC] = state
	return nil
}
func (r *rows) TakeOIDCState(_ context.Context, state identity.OIDCState, now time.Time) (time.Time, error) {
	saved := r.pending[state.StateMAC]
	if saved.BrowserMAC != state.BrowserMAC || !saved.ExpiresAt.After(now) {
		return time.Time{}, nil
	}
	delete(r.pending, state.StateMAC)
	return saved.ExpiresAt, nil
}
func (r *rows) EmergencyNotice(context.Context, work.ID, model.SubjectID) error {
	if r.failNotice {
		return errAudit
	}
	r.notices++
	return nil
}
func (r *rows) LatestEmergencyNotice(context.Context) (time.Time, error) {
	if r.notices == 0 {
		return time.Time{}, nil
	}
	return time.Unix(1700000000, 0), nil
}
