package mcpauth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
)

type Verifier struct {
	source      Source
	supported   map[string]string
	pinned      config
	initial     policy
	key         *rsa.PublicKey
	parser      *jwt.Parser
	metadata    oauthex.ProtectedResourceMetadata
	metadataURL string
}

func New(origin string, source Source, supported map[string]string) (*Verifier, error) {
	if _, err := middleware.ManagementOrigin(origin); err != nil || !strings.HasPrefix(origin, "https://") {
		return nil, errConfig
	}
	cfg, initial, err := load(source, supported)
	if err != nil || len(initial.grants) == 0 {
		return nil, errConfig
	}
	key, err := signingKey(cfg.PublicKey)
	if err != nil {
		return nil, err
	}
	resource := origin + Path
	scopes := []string{Read}
	for _, grant := range initial.grants {
		if slices.ContainsFunc(grant.Operations, func(op string) bool { return supported[op] == Plan }) {
			scopes = append(scopes, Plan)
			break
		}
	}
	return &Verifier{
		source: source, supported: maps.Clone(supported), pinned: cfg, initial: initial, key: key,
		parser: jwt.NewParser(jwt.WithValidMethods([]string{"RS256"}), jwt.WithStrictDecoding(),
			jwt.WithIssuer(cfg.Issuer), jwt.WithAudience(resource), jwt.WithExpirationRequired(),
			jwt.WithNotBeforeRequired(), jwt.WithIssuedAt()),
		metadataURL: origin + MetadataPath,
		metadata: oauthex.ProtectedResourceMetadata{
			Resource: resource, AuthorizationServers: []string{cfg.Issuer},
			ScopesSupported: scopes, BearerMethodsSupported: []string{"header"},
		},
	}, nil
}

// Metadata is guarded by the same Host and Origin checks as the management API.
func (v *Verifier) Metadata(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v.metadata)
}

func (v *Verifier) Require(next http.Handler) http.Handler {
	return auth.RequireBearerToken(v.verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: v.metadataURL, Scopes: []string{Read},
	})(next)
}

func (v *Verifier) Challenge(w http.ResponseWriter, insufficient bool) {
	challenge := `Bearer resource_metadata="` + v.metadataURL + `"`
	if insufficient {
		challenge += `, error="insufficient_scope", scope="mcp:read mcp:plan"`
	} else {
		challenge += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", challenge)
}

type claims struct {
	jwt.RegisteredClaims
	ClientID     string          `json:"client_id"`
	Scope        string          `json:"scope"`
	Confirmation json.RawMessage `json:"cnf"`
}

// Keep claim names case-sensitive and reject duplicate members. The JWT
// parser still owns signature, algorithm, issuer, audience and time checks.
func (c *claims) UnmarshalJSON(data []byte) error {
	type exact claims
	return jsonv2.Unmarshal(data, (*exact)(c))
}

func (v *Verifier) verify(_ context.Context, raw string, r *http.Request) (*auth.TokenInfo, error) {
	if len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("Cookie")) != 0 || len(raw) > 8192 {
		return nil, auth.ErrInvalidToken
	}
	encoded, _, ok := strings.Cut(raw, ".")
	header, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if !ok || err != nil || !jsontext.Value(header).IsValid() {
		return nil, auth.ErrInvalidToken
	}
	var c claims
	token, err := v.parser.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
		if len(t.Header) != 3 || t.Header["typ"] != "at+jwt" || t.Header["kid"] != v.pinned.KeyID {
			return nil, auth.ErrInvalidToken
		}
		return v.key, nil
	})
	if err != nil || !token.Valid || len(c.Audience) != 1 || c.Audience[0] != v.metadata.Resource ||
		c.IssuedAt == nil || !c.ExpiresAt.After(c.IssuedAt.Time) || c.ExpiresAt.Sub(c.IssuedAt.Time) > 5*time.Minute ||
		len(c.Confirmation) != 0 || !identifier(c.ID) || !identifier(c.ClientID) || !identifier(c.Subject) {
		return nil, auth.ErrInvalidToken
	}
	scopes := strings.Split(c.Scope, " ")
	for i, scope := range scopes {
		if scope != Read && scope != Plan || slices.Contains(scopes[:i], scope) {
			return nil, auth.ErrInvalidToken
		}
	}
	key := client{c.Subject, c.ClientID}
	grant, ok := v.current(key, c.ID)
	if !ok {
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{Expiration: c.ExpiresAt.Time, UserID: grant.AI.Token.String(),
		Scopes: scopes, Extra: map[string]any{"binding": verifiedBinding{key, c.ID, grant}}}, nil
}

// A file change can revoke a token or narrow an existing binding immediately.
// Neither a new authority nor expanded access is trusted until a restart.
func (v *Verifier) current(key client, tokenID string) (Grant, bool) {
	pinned, ok := v.initial.grants[key]
	if !ok || v.initial.revoked[tokenID] {
		return Grant{}, false
	}
	cfg, live, err := load(v.source, v.supported)
	if err != nil || cfg.Issuer != v.pinned.Issuer || cfg.KeyID != v.pinned.KeyID ||
		cfg.PublicKey != v.pinned.PublicKey || live.revoked[tokenID] {
		return Grant{}, false
	}
	grant, ok := live.grants[key]
	if !ok || grant.AI != pinned.AI {
		return Grant{}, false
	}
	grant.Operations = slices.DeleteFunc(grant.Operations, func(op string) bool {
		return !slices.Contains(pinned.Operations, op)
	})
	return grant, len(grant.Operations) > 0
}

type Access struct {
	Grant
	ExpiresAt time.Time
	CanPlan   bool
}

type verifiedBinding struct {
	key     client
	tokenID string
	initial Grant
}

// The issuer signature is verified before accepting the message body. Check
// the local binding again after the body arrives so revoking the subject,
// client or token while a request is in flight cannot leave stale access.
func (v *Verifier) FromContext(ctx context.Context) (Access, bool) {
	info := auth.TokenInfoFromContext(ctx)
	if info == nil || !info.Expiration.After(time.Now()) || !slices.Contains(info.Scopes, Read) {
		return Access{}, false
	}
	signed, ok := info.Extra["binding"].(verifiedBinding)
	if !ok {
		return Access{}, false
	}
	grant, ok := v.current(signed.key, signed.tokenID)
	if !ok || grant.AI != signed.initial.AI {
		return Access{}, false
	}
	grant.Operations = slices.DeleteFunc(grant.Operations, func(op string) bool {
		return !slices.Contains(signed.initial.Operations, op)
	})
	if len(grant.Operations) == 0 || !info.Expiration.After(time.Now()) {
		return Access{}, false
	}
	return Access{Grant: grant, ExpiresAt: info.Expiration, CanPlan: slices.Contains(info.Scopes, Plan)}, true
}
