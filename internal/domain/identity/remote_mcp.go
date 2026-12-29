package identity

import (
	"context"
	"net/netip"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

// RemoteAIGrant is an installation-configured delegation for one verified
// OAuth subject and client. These identifiers are never accepted as proof.
type RemoteAIGrant struct {
	Organization work.ID
	User         model.SubjectID
	Token        work.ID
}

type remoteAIReader interface {
	RemoteAIGrant(context.Context, RemoteAIGrant) (TokenRecord, error)
}

// AuthenticateRemoteAI resolves a server-side binding after OAuth validation.
// Use the same issuer, revocation, trust, expiry and network checks as stdio.
func (s *Service) AuthenticateRemoteAI(ctx context.Context, grant RemoteAIGrant, peer netip.Addr) (AuthenticatedToken, error) {
	if grant.Organization == (work.ID{}) || grant.Token == (work.ID{}) || grant.User == (model.SubjectID{}) || !peer.IsValid() {
		return AuthenticatedToken{}, rejectedCredential("invalid")
	}
	return s.authenticateToken(ctx, TokenAI, peer, func(ctx context.Context, rows Rows) (TokenRecord, error) {
		reader, ok := rows.(remoteAIReader)
		if !ok {
			return TokenRecord{}, rejectedCredential("invalid")
		}
		token, err := reader.RemoteAIGrant(ctx, grant)
		if err != nil {
			return TokenRecord{}, err
		}
		if token.ID != grant.Token || token.Scope.OrganizationID != grant.Organization || token.Issuer != grant.User {
			return TokenRecord{}, rejectedCredential("invalid")
		}
		return token, nil
	})
}
