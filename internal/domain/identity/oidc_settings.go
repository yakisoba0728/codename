package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// The proof covers this exact RFC 8785 object, including link ordering,
// removals, password policy and a digest of any write-only replacement key.
// The administrator's local password is independent reauthentication evidence.
type OIDCChange struct {
	Generation         int64         `json:"generation"`
	Issuer             string        `json:"issuer"`
	ClientID           string        `json:"clientId"`
	Confidential       bool          `json:"confidential"`
	ClientSecretSHA256 string        `json:"clientSecretSHA256,omitempty"`
	PasswordDisabled   bool          `json:"passwordDisabled"`
	Mappings           []OIDCBinding `json:"mappings"`
}

type OIDCBinding struct {
	Account string `json:"account"`
	Subject string `json:"subject,omitempty"`
	LinkID  string `json:"linkId,omitempty"`
}

func (s *Service) ConfigureOIDC(ctx context.Context, session ports.HumanSession, provider OIDCProvider, input OIDCChange,
	password, secret secretvalue.Value, proof ports.StepUpToken) error {
	const action = "configureOIDC"
	return s.mutate(ctx, action, session.Subject, func(ctx context.Context, rows Rows) (model.SubjectID, error) {
		old, admin, err := s.oidcAdmin(ctx, rows, session, true)
		if err != nil {
			return session.Subject, err
		}
		if !loginPath(ctx).private(old) {
			return admin.ID, errcode.AUTH002
		}
		if old.Generation != input.Generation {
			return admin.ID, errcode.RES002
		}
		change := securityChange{action: action, target: work.ID(admin.ID), body: input}
		if err := s.consumeSecurityChange(ctx, rows, session, change, proof); err != nil {
			return admin.ID, err
		}
		if !s.allowSubject(&s.sessionAttempts, session.ID[:]) {
			return admin.ID, errcode.AUTH004
		}
		if err := s.checkPassword(ctx, s.passwordWork, admin, password); err != nil {
			return admin.ID, err
		}
		return admin.ID, s.replaceOIDC(ctx, rows, provider, old, admin.ID, input, secret)
	})
}

func (s *Service) replaceOIDC(ctx context.Context, rows Rows, provider OIDCProvider, old OIDCPolicy, admin model.SubjectID, input OIDCChange, secret secretvalue.Value) error {
	if input.Mappings == nil || len(input.Mappings) > 64 || !input.validProvider(provider) {
		return errcode.REQ006
	}
	same := old.Current && old.Issuer == input.Issuer && old.ClientID == input.ClientID
	next := OIDCPolicy{Generation: old.Generation, Issuer: input.Issuer, ClientID: input.ClientID, EmergencyAdmin: admin, PasswordDisabled: input.PasswordDisabled}
	sealed, err := s.prepareSecret(input, old, same, secret)
	if err != nil {
		return err
	}
	next.SealedSecret = sealed
	links, err := s.resolveOIDCLinks(ctx, rows, input, same)
	if err != nil {
		return err
	}
	if input.ClientSecretSHA256 != "" || input.Confidential != (len(old.SealedSecret) > 0) {
		for i := range links {
			links[i].Linked = false
		}
	}
	// A tested OIDC login must exist before closing the password route. A
	// change to either the provider or its secret requires another test.
	if input.PasswordDisabled && (!same || input.ClientSecretSHA256 != "" || input.Confidential != (len(old.SealedSecret) > 0) ||
		!slices.ContainsFunc(links, func(link OIDCLink) bool { return link.UserID == admin && link.Linked })) {
		return errcode.REQ006
	}
	return rows.ReplaceOIDC(ctx, next, links)
}

func (input OIDCChange) validProvider(provider OIDCProvider) bool {
	if input.Issuer == "" {
		return input.ClientID == "" && !input.Confidential && !input.PasswordDisabled && len(input.Mappings) == 0
	}
	return provider != nil && provider.ValidIssuer(input.Issuer) && validOIDCIdentifier(input.ClientID) && len(input.Mappings) > 0
}

func validOIDCIdentifier(value string) bool {
	return len(value) > 0 && len(value) <= 255 && strings.IndexFunc(value, func(r rune) bool { return r < 0x20 || r > 0x7e }) < 0
}

func (s *Service) prepareSecret(input OIDCChange, old OIDCPolicy, same bool, secret secretvalue.Value) ([]byte, error) {
	var sealed []byte
	err := secret.Reveal(func(raw []byte) error {
		sum := sha256.Sum256(raw)
		if !input.Confidential || len(raw) > 1024 || input.ClientSecretSHA256 != hex.EncodeToString(sum[:]) {
			return errcode.REQ006
		}
		aad := s.mac("oidc-client-secret", []byte(input.Issuer), []byte(input.ClientID))
		nonce := make([]byte, s.sealer.NonceSize())
		rand.Read(nonce)
		sealed = s.sealer.Seal(nonce, nonce, raw, aad[:])
		return nil
	})
	if !errors.Is(err, secretvalue.ErrUnavailable) {
		return sealed, err
	}
	if input.ClientSecretSHA256 != "" {
		return nil, errcode.REQ006
	}
	if !input.Confidential {
		return nil, nil
	}
	if !same || len(old.SealedSecret) == 0 {
		return nil, errcode.REQ006
	}
	return old.SealedSecret, nil
}

func (s *Service) openOIDCSecret(p OIDCPolicy) (secretvalue.Value, error) {
	if len(p.SealedSecret) == 0 {
		return secretvalue.Value{}, nil
	}
	size := s.sealer.NonceSize()
	if len(p.SealedSecret) <= size+s.sealer.Overhead() {
		return secretvalue.Value{}, errcode.AUTH001
	}
	aad := s.mac("oidc-client-secret", []byte(p.Issuer), []byte(p.ClientID))
	raw, err := s.sealer.Open(nil, p.SealedSecret[:size], p.SealedSecret[size:], aad[:])
	if err != nil {
		return secretvalue.Value{}, errcode.AUTH001
	}
	defer clear(raw)
	return secretvalue.New(raw), nil
}

func (s *Service) resolveOIDCLinks(ctx context.Context, rows Rows, input OIDCChange, same bool) ([]OIDCLink, error) {
	retained := make(map[string]OIDCLink)
	if same {
		prior, err := rows.OIDCLinks(ctx)
		if err != nil {
			return nil, err
		}
		for _, link := range prior {
			retained[link.ID.String()] = link
		}
	}
	links := make([]OIDCLink, len(input.Mappings))
	users := make(map[model.SubjectID]bool)
	subjects := make(map[work.Digest]bool)
	for i, item := range input.Mappings {
		user, err := mappedAccount(ctx, rows, item.Account)
		if err != nil {
			return nil, err
		}
		link, err := s.oidcLink(input.Issuer, user.ID, item, retained)
		if err != nil {
			return nil, err
		}
		if users[user.ID] || subjects[link.SubjectMAC] {
			return nil, errcode.REQ006
		}
		users[user.ID], subjects[link.SubjectMAC] = true, true
		links[i] = link
	}
	return links, nil
}

func (s *Service) oidcLink(issuer string, user model.SubjectID, item OIDCBinding, retained map[string]OIDCLink) (OIDCLink, error) {
	if item.LinkID != "" {
		prior, ok := retained[item.LinkID]
		if !ok || prior.UserID != user || item.Subject != "" {
			return OIDCLink{}, errcode.REQ006
		}
		return prior, nil
	}
	if !validOIDCIdentifier(item.Subject) {
		return OIDCLink{}, errcode.REQ006
	}
	id, err := s.newID()
	if err != nil {
		return OIDCLink{}, err
	}
	return OIDCLink{ID: id, UserID: user, SubjectMAC: s.mac("oidc-subject", []byte(issuer), []byte(item.Subject))}, nil
}

func mappedAccount(ctx context.Context, rows Rows, account string) (User, error) {
	if !validAccount(account) {
		return User{}, errcode.REQ006
	}
	match, err := rows.UserByName(ctx, account)
	if err != nil {
		return User{}, err
	}
	if match.ID == (model.SubjectID{}) {
		return User{}, errcode.REQ006
	}
	current, err := rows.User(ctx, match.ID)
	if err != nil {
		return User{}, err
	}
	member, err := rows.OIDCMember(ctx, current.ID)
	if err != nil {
		return User{}, err
	}
	if !member || current.Account != account || !active(current, match.CredentialGeneration) || len(current.TOTPCiphertext) == 0 || current.PasswordPHC == "" {
		return User{}, errcode.REQ006
	}
	return current, nil
}
