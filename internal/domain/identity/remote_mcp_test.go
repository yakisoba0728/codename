package identity_test

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Even a storage adapter that returns a wrong row cannot substitute a grant.
func (r *rows) RemoteAIGrant(_ context.Context, grant identity.RemoteAIGrant) (identity.TokenRecord, error) {
	return r.tokens[grant.Token], nil
}

func TestRemoteAIBindingRechecksDelegation(t *testing.T) {
	f := newFixture(t)
	grantee := identity.RemoteAIGrant{Organization: work.ID{2}, User: model.SubjectID{3}, Token: work.ID{4}}
	user := identity.User{ID: grantee.User, CredentialGeneration: 5}
	f.store.rows.user = user
	peer := netip.MustParseAddr("192.0.2.17")
	token := identity.TokenRecord{
		ID: grantee.Token, Issuer: grantee.User, ExpiresAt: f.clock.Now().Add(time.Hour),
		TrustGeneration: 1, CredentialGeneration: user.CredentialGeneration,
		TokenSpec: identity.TokenSpec{
			Kind: identity.TokenAI, Scope: model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: grantee.Organization,
				ProjectID: work.ID{6}, EnvironmentID: work.ID{7}},
			Permissions: []string{"releases:read"}, Toolsets: []string{"read"}, Risk: model.RiskRead,
			IPs: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
		},
	}
	f.store.rows.tokens[token.ID] = token
	grant := must(f.svc.AuthenticateRemoteAI(f.ctx, grantee, peer))(t)
	if grant.Principal.Kind() != model.SubjectAutomation || grant.Principal.ID() != model.SubjectID(token.ID) ||
		grant.Scope != token.Scope || grant.Kind != identity.TokenAI || grant.Risk != model.RiskRead ||
		len(grant.Permissions) != 1 || grant.Permissions[0] != "releases:read" || len(grant.Toolsets) != 1 || grant.Toolsets[0] != "read" {
		t.Fatalf("unexpected remote principal or permissions: %+v", grant)
	}
	for _, addr := range []netip.Addr{{}, netip.MustParseAddr("192.0.3.17")} {
		_, err := f.svc.AuthenticateRemoteAI(f.ctx, grantee, addr)
		check(t, err, errcode.AUTH001)
	}
	for _, test := range []struct {
		name   string
		mutate func(*identity.TokenRecord, *identity.User)
	}{
		{"grant", func(r *identity.TokenRecord, _ *identity.User) { r.ID[0]++ }},
		{"organization", func(r *identity.TokenRecord, _ *identity.User) { r.Scope.OrganizationID[0]++ }},
		{"installation", func(r *identity.TokenRecord, _ *identity.User) { r.Scope.InstallationID[0]++ }},
		{"issuer", func(r *identity.TokenRecord, _ *identity.User) { r.Issuer[0]++ }},
		{"human token", func(r *identity.TokenRecord, _ *identity.User) { r.Kind = identity.TokenPAT }},
		{"CI", func(r *identity.TokenRecord, _ *identity.User) { r.Kind = identity.TokenCI }},
		{"revoked", func(r *identity.TokenRecord, _ *identity.User) { r.RevokedAt = f.clock.Now() }},
		{"expired", func(r *identity.TokenRecord, _ *identity.User) { r.ExpiresAt = f.clock.Now() }},
		{"membership lost", func(r *identity.TokenRecord, _ *identity.User) { r.IssuerRevoked = true }},
		{"trust reset", func(r *identity.TokenRecord, _ *identity.User) { r.TrustGeneration++ }},
		{"credentials reset", func(_ *identity.TokenRecord, user *identity.User) { user.CredentialGeneration++ }},
		{"disabled", func(_ *identity.TokenRecord, user *identity.User) { user.Disabled = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed, issuer := token, user
			test.mutate(&changed, &issuer)
			f.store.rows.tokens[token.ID], f.store.rows.user = changed, issuer
			_, err := f.svc.AuthenticateRemoteAI(f.ctx, grantee, peer)
			check(t, err, errcode.AUTH001)
		})
	}
}
