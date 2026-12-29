package identity

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

// OIDCProvider is the only boundary that handles provider tokens. The only
// claim that may leave it is the verified, case-sensitive subject.
type OIDCProvider interface {
	ValidIssuer(string) bool
	AuthorizationURL(context.Context, OIDCRequest) (string, error)
	Exchange(context.Context, OIDCRequest, string, secretvalue.Value, secretvalue.Value) (string, error)
}

type OIDCRequest struct {
	Issuer, ClientID, RedirectURL string
	Confidential                  bool
	State, Nonce, Verifier        string
}
