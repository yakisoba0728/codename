package identity

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// Use one exact HTTPS origin and its entire hostname as the RP ID. Neither
// the Host header nor client-supplied options choose a relying party.
const (
	passkeyLimit = 8
	passkeyTTL   = 2 * time.Minute
)

type passkeyUser struct {
	handle      work.Digest
	name        string
	credentials []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return u.handle[:] }
func (u passkeyUser) WebAuthnName() string                       { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.name }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

type passkeyRP struct {
	origin string
	auth   *webauthn.WebAuthn
	user   passkeyUser
	keys   []PasskeyRecord
}

func newWebAuthn(origin string) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		origin != "https://"+u.Host || u.Host != strings.ToLower(u.Host) ||
		strings.HasSuffix(u.Hostname(), ".") || net.ParseIP(u.Hostname()) != nil {
		return nil, errcode.AUTH002
	}
	timeout := webauthn.TimeoutConfig{Timeout: passkeyTTL}
	rp, err := webauthn.New(&webauthn.Config{
		RPID: u.Hostname(), RPDisplayName: "Codename", RPOrigins: []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			UserVerification: protocol.VerificationRequired, ResidentKey: protocol.ResidentKeyRequirementPreferred,
		},
		AttestationPreference: protocol.PreferNoAttestation,
		Timeouts:              webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
	if err != nil {
		return nil, errcode.AUTH002
	}
	return rp, nil
}

func (s *Service) passkeyRP(ctx context.Context, rows Rows, user User, origin string) (passkeyRP, error) {
	trusted, err := rows.PasskeyOrigin(ctx, user.ID)
	if err != nil {
		return passkeyRP{}, err
	}
	if trusted == "" || trusted != origin {
		return passkeyRP{}, errcode.AUTH002
	}
	auth, err := newWebAuthn(trusted)
	if err != nil {
		return passkeyRP{}, err
	}
	keys, err := rows.ActivePasskeys(ctx, user.ID)
	if err != nil {
		return passkeyRP{}, err
	}
	if len(keys) > passkeyLimit {
		return passkeyRP{}, errcode.PLATFORM001
	}
	actor := passkeyUser{handle: s.mac("passkey-user-handle", user.ID[:]), name: user.Account,
		credentials: make([]webauthn.Credential, len(keys))}
	for i, key := range keys {
		credential := &actor.credentials[i]
		if json.Unmarshal(key.Credential, credential) != nil || len(credential.ID) == 0 || len(credential.PublicKey) == 0 ||
			!credential.Flags.UserPresent || !credential.Flags.UserVerified || credential.Authenticator.CloneWarning {
			return passkeyRP{}, errcode.PLATFORM001
		}
	}
	return passkeyRP{origin: origin, user: actor, auth: auth, keys: keys}, nil
}

// The library creates random challenges. The application checks expiry using
// its transaction clock, including the earlier of ceremony and session expiry.
type passkeySession struct {
	Registration bool
	Data         webauthn.SessionData
}

func (rp passkeyRP) saveSession(step *StepUp, data *webauthn.SessionData, registration bool) error {
	data.Origin = rp.origin
	state, err := json.Marshal(passkeySession{Registration: registration, Data: *data})
	if err != nil || len(state) > 24576 {
		return errcode.PLATFORM001
	}
	step.WebAuthnSession = state
	return nil
}

func (rp passkeyRP) readSession(step StepUp, registration bool) (webauthn.SessionData, error) {
	var saved passkeySession
	if json.Unmarshal(step.WebAuthnSession, &saved) != nil || saved.Registration != registration ||
		saved.Data.Origin != rp.origin || saved.Data.RelyingPartyID != rp.auth.Config.RPID ||
		saved.Data.UserVerification != protocol.VerificationRequired || saved.Data.Challenge == "" ||
		!bytes.Equal(saved.Data.UserID, rp.user.WebAuthnID()) {
		return webauthn.SessionData{}, errcode.AUTH003
	}
	return saved.Data, nil
}

// Check the flags on this ceremony, not the stored credential's sticky
// uvInitialized flag. Also reject embedding, even under a related origin.
func (rp passkeyRP) verified(client protocol.CollectedClientData, flags protocol.AuthenticatorFlags) bool {
	return flags.HasUserPresent() && flags.HasUserVerified() &&
		client.Origin == rp.origin && !client.CrossOrigin && client.TopOrigin == ""
}

func (rp passkeyRP) credentialIDs() []string {
	ids := make([]string, len(rp.user.credentials))
	for i, c := range rp.user.credentials {
		ids[i] = base64.RawURLEncoding.EncodeToString(c.ID)
	}
	return ids
}

func credentialResponse(id string, response map[string]string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(id)
	if err != nil || len(raw) == 0 || len(raw) > 1023 || base64.RawURLEncoding.EncodeToString(raw) != id {
		return nil, errcode.AUTH003
	}
	body, err := json.Marshal(map[string]any{"type": "public-key", "id": id, "rawId": id, "response": response})
	if err != nil || len(body) > 49152 {
		return nil, errcode.AUTH003
	}
	return body, nil
}

func encodeCredential(credential *webauthn.Credential) ([]byte, error) {
	// Retain the public key, counter and flags, never the challenge, signed
	// client data, attestation object, extension outputs or device identifiers.
	credential.Attestation = webauthn.CredentialAttestation{}
	credential.Extensions = webauthn.CredentialExtensions{}
	credential.Authenticator.AAGUID = nil
	data, err := json.Marshal(credential)
	if err != nil || len(data) > 8192 {
		return nil, errcode.AUTH003
	}
	return data, nil
}

func (rp passkeyRP) createCredential(step StepUp, input PasskeyRegistration) (*webauthn.Credential, error) {
	data, err := rp.readSession(step, true)
	if err != nil {
		return nil, err
	}
	raw, err := credentialResponse(input.CredentialID, map[string]string{
		"clientDataJSON": input.ClientDataJSON, "attestationObject": input.AttestationObject,
	})
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	parsed, err := protocol.ParseCredentialCreationResponseBytes(raw)
	if err != nil || parsed.Response.AttestationObject.Format != string(protocol.AttestationFormatNone) ||
		!rp.verified(parsed.Response.CollectedClientData, parsed.Response.AttestationObject.AuthData.Flags) {
		return nil, errcode.AUTH003
	}
	key, err := rp.auth.CreateCredential(rp.user, data, parsed)
	if err != nil || !bytes.Equal(key.ID, parsed.RawID) || len(key.PublicKey) == 0 {
		return nil, errcode.AUTH003
	}
	return key, nil
}

func (rp passkeyRP) validateAssertion(step StepUp, input PasskeyAssertion) (*webauthn.Credential, error) {
	data, err := rp.readSession(step, false)
	if err != nil || len(data.AllowedCredentialIDs) == 0 {
		return nil, errcode.AUTH003
	}
	raw, err := credentialResponse(input.CredentialID, map[string]string{
		"clientDataJSON": input.ClientDataJSON, "authenticatorData": input.AuthenticatorData,
		"signature": input.Signature, "userHandle": input.UserHandle,
	})
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	parsed, err := protocol.ParseCredentialRequestResponseBytes(raw)
	if err != nil || !rp.verified(parsed.Response.CollectedClientData, parsed.Response.AuthenticatorData.Flags) {
		return nil, errcode.AUTH003
	}
	key, err := rp.auth.ValidateLogin(rp.user, data, parsed)
	if err != nil || key.Authenticator.CloneWarning {
		return nil, errcode.AUTH003
	}
	return key, nil
}
