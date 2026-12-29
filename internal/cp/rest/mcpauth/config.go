// Package mcpauth implements the resource server for the management MCP endpoint.
// It never discovers an issuer or fetches keys named by an untrusted token.
package mcpauth

import (
	"crypto/rsa"
	"crypto/x509"
	json "encoding/json/v2"
	"encoding/pem"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	Path           = "/mcp"
	MetadataPath   = "/.well-known/oauth-protected-resource/mcp"
	Read           = "mcp:read"
	Plan           = "mcp:plan"
	MaxConfigBytes = 64 << 10
)

var errConfig = errors.New("invalid remote MCP configuration")

// Source returns the private, operator-controlled file. The verifier checks it
// on every authenticated request so that removing a grant takes effect at once.
type Source func() ([]byte, error)

type config struct {
	Issuer    string    `json:"issuer"`
	KeyID     string    `json:"keyId"`
	PublicKey string    `json:"publicKey"`
	Bindings  []binding `json:"bindings"`
	Revoked   []string  `json:"revokedTokenIds,omitempty"`
}

type binding struct {
	Subject      string   `json:"subject"`
	ClientID     string   `json:"clientId"`
	Organization string   `json:"orgId"`
	User         string   `json:"userId"`
	Token        string   `json:"grantId"`
	Operations   []string `json:"operations"`
}

type client struct{ subject, id string }

type Grant struct {
	AI         identity.RemoteAIGrant
	Operations []string
}

type policy struct {
	grants  map[client]Grant
	revoked map[string]bool
}

func load(source Source, supported map[string]string) (config, policy, error) {
	if source == nil {
		return config{}, policy{}, errConfig
	}
	raw, err := source()
	var cfg config
	if err != nil || len(raw) > MaxConfigBytes || json.Unmarshal(raw, &cfg, json.RejectUnknownMembers(true)) != nil ||
		!validIssuer(cfg.Issuer) || !identifier(cfg.KeyID) || cfg.Bindings == nil {
		return config{}, policy{}, errConfig
	}
	p := policy{grants: make(map[client]Grant), revoked: make(map[string]bool)}
	tokens := make(map[work.ID]bool)
	for _, b := range cfg.Bindings {
		id := client{b.Subject, b.ClientID}
		grant, err := b.parse(supported)
		if _, seen := p.grants[id]; seen || err != nil || tokens[grant.AI.Token] {
			return config{}, policy{}, errConfig
		}
		p.grants[id], tokens[grant.AI.Token] = grant, true
	}
	for _, id := range cfg.Revoked {
		if !identifier(id) || p.revoked[id] {
			return config{}, policy{}, errConfig
		}
		p.revoked[id] = true
	}
	return cfg, p, nil
}

func (b binding) parse(supported map[string]string) (Grant, error) {
	org, orgErr := work.ParseID(b.Organization)
	user, userErr := work.ParseID(b.User)
	token, tokenErr := work.ParseID(b.Token)
	if orgErr != nil || userErr != nil || tokenErr != nil || org == (work.ID{}) || user == (work.ID{}) || token == (work.ID{}) ||
		!identifier(b.Subject) || !identifier(b.ClientID) || len(b.Operations) == 0 {
		return Grant{}, errConfig
	}
	for i, op := range b.Operations {
		if supported[op] == "" || slices.Contains(b.Operations[:i], op) {
			return Grant{}, errConfig
		}
	}
	if slices.Contains(b.Operations, "getChangePlan") && !slices.ContainsFunc(b.Operations, func(op string) bool {
		return op != "getChangePlan" && supported[op] == Plan
	}) {
		return Grant{}, errConfig
	}
	return Grant{
		AI:         identity.RemoteAIGrant{Organization: org, User: model.SubjectID(user), Token: token},
		Operations: b.Operations,
	}, nil
}

func identifier(value string) bool {
	return value != "" && len(value) <= 256 && !strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	})
}

func validIssuer(issuer string) bool {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || issuer != "https://"+u.Host+u.Path ||
		strings.ContainsAny(u.Path, "\\\"") || strings.Contains(u.Path, "//") {
		return false
	}
	if _, err := middleware.ManagementOrigin("https://" + u.Host); err != nil {
		return false
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." || strings.ContainsFunc(segment, unicode.IsSpace) {
			return false
		}
	}
	return true
}

// Only a public RSA key in a single PKIX PEM block is a valid trust anchor.
func signingKey(text string) (*rsa.PublicKey, error) {
	block, rest := pem.Decode([]byte(text))
	if block == nil || block.Type != "PUBLIC KEY" || len(block.Headers) != 0 ||
		!strings.HasPrefix(text, "-----BEGIN PUBLIC KEY-----") || len(rest) != 0 {
		return nil, errConfig
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := parsed.(*rsa.PublicKey)
	if err != nil || !ok || key.N.BitLen() < 2048 || key.N.BitLen() > 8192 {
		return nil, errConfig
	}
	return key, nil
}
