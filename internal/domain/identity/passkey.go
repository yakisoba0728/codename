package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/requestproof"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

type PasskeyOptions struct {
	RPID, Challenge string
	CredentialIDs   []string
	TimeoutMS       int
}

type RegistrationOptions struct {
	PasskeyOptions
	RegistrationID       work.ID
	ExpiresAt            time.Time
	UserHandle, UserName string
	Algorithms           []int
}

type PasskeyRegistration struct {
	RegistrationID    work.ID `json:"registrationId"`
	Label             string  `json:"label"`
	CredentialID      string  `json:"credentialId"`
	ClientDataJSON    string  `json:"clientDataJSON"`
	AttestationObject string  `json:"attestationObject"`
}

type PasskeyAssertion struct {
	CredentialID, ClientDataJSON, AuthenticatorData, Signature, UserHandle string
}

func (s *Service) ListPasskeys(ctx context.Context, session ports.HumanSession, origin string) ([]PasskeyInfo, error) {
	var result []PasskeyInfo
	err := s.store.InIdentityTx(ctx, s.installation, func(ctx context.Context, rows Rows) error {
		user, err := liveSession(ctx, rows, session, s.clock.Now())
		if err != nil {
			return err
		}
		rp, err := s.passkeyRP(ctx, rows, user, origin)
		if err != nil {
			return err
		}
		result = make([]PasskeyInfo, len(rp.keys))
		for i, key := range rp.keys {
			result[i] = key.PasskeyInfo
		}
		return nil
	})
	return result, err
}

func (s *Service) BeginPasskeyRegistration(ctx context.Context, session ports.HumanSession, origin string) (RegistrationOptions, error) {
	id, err := s.newID()
	if err != nil {
		return RegistrationOptions{}, err
	}
	var options RegistrationOptions
	err = s.mutate(ctx, "startPasskeyRegistration", session.Subject, func(ctx context.Context, rows Rows) (model.SubjectID, error) {
		now := s.clock.Now()
		user, err := liveSession(ctx, rows, session, now)
		if err != nil {
			return session.Subject, err
		}
		if !s.allowSubject(&s.sessionAttempts, session.ID[:]) {
			return session.Subject, errcode.AUTH004
		}
		rp, err := s.passkeyRP(ctx, rows, user, origin)
		if err != nil {
			return session.Subject, err
		}
		step := StepUp{ID: model.ChallengeID(id), SessionID: session.ID,
			Binding: s.registrationBinding(id, session, origin), ExpiresAt: minTime(now.Add(passkeyTTL), session.ExpiresAt)}
		if options, err = rp.registrationOptions(&step, now); err != nil {
			return session.Subject, err
		}
		return session.Subject, rows.InsertStepUp(ctx, step)
	})
	if err != nil {
		return RegistrationOptions{}, err
	}
	return options, nil
}

func (s *Service) registrationBinding(id work.ID, session ports.HumanSession, origin string) work.Digest {
	return s.mac("passkey-registration", id[:], session.ID[:], session.Subject[:], []byte(origin))
}

func (rp passkeyRP) registrationOptions(step *StepUp, now time.Time) (RegistrationOptions, error) {
	if len(rp.keys) >= passkeyLimit {
		return RegistrationOptions{}, errcode.REQ006
	}
	exclude := make([]protocol.CredentialDescriptor, len(rp.user.credentials))
	for i, credential := range rp.user.credentials {
		exclude[i] = credential.Descriptor()
	}
	_, data, err := rp.auth.BeginRegistration(rp.user, webauthn.WithExclusions(exclude),
		webauthn.WithCredentialParameters(webauthn.CredentialParametersRecommendedL3()))
	if err != nil {
		return RegistrationOptions{}, errcode.PLATFORM001
	}
	if err := rp.saveSession(step, data, true); err != nil {
		return RegistrationOptions{}, err
	}
	algorithms := make([]int, len(data.CredParams))
	for i, param := range data.CredParams {
		algorithms[i] = int(param.Algorithm)
	}
	return RegistrationOptions{RegistrationID: work.ID(step.ID), ExpiresAt: step.ExpiresAt,
		UserHandle: base64.RawURLEncoding.EncodeToString(rp.user.WebAuthnID()), UserName: rp.user.name,
		Algorithms: algorithms, PasskeyOptions: rp.options(data.Challenge, step.ExpiresAt.Sub(now))}, nil
}

func (rp passkeyRP) options(challenge string, ttl time.Duration) PasskeyOptions {
	return PasskeyOptions{RPID: rp.auth.Config.RPID, Challenge: challenge,
		CredentialIDs: rp.credentialIDs(), TimeoutMS: max(1, int(ttl.Milliseconds()))}
}

func validPasskeyLabel(label string) bool {
	return label != "" && strings.TrimSpace(label) == label && utf8.ValidString(label) &&
		utf8.RuneCountInString(label) <= 64 && strings.IndexFunc(label, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	}) < 0
}

func (s *Service) FinishPasskeyRegistration(ctx context.Context, session ports.HumanSession, origin string, input PasskeyRegistration, proof ports.StepUpToken) error {
	const action = "finishPasskeyRegistration"
	if !validPasskeyLabel(input.Label) || input.RegistrationID == (work.ID{}) {
		return s.reject(ctx, action, session.Subject, errcode.REQ006)
	}
	change := securityChange{action: action, target: input.RegistrationID, body: input}
	return s.changePasskeys(ctx, session, origin, change, proof, func(ctx context.Context, rows Rows, user User, rp passkeyRP) error {
		return s.registerPasskey(ctx, rows, user, session, rp, input)
	})
}

func (s *Service) registerPasskey(ctx context.Context, rows Rows, user User, session ports.HumanSession, rp passkeyRP, input PasskeyRegistration) error {
	id := input.RegistrationID
	step, err := rows.StepUp(ctx, model.ChallengeID(id))
	if err != nil {
		return err
	}
	if step.ID != model.ChallengeID(id) || step.SessionID != session.ID || step.ProofMAC != (work.Digest{}) ||
		step.Binding != s.registrationBinding(id, session, rp.origin) || !step.ExpiresAt.After(s.clock.Now()) {
		return errcode.AUTH003
	}
	if len(rp.keys) >= passkeyLimit || slices.ContainsFunc(rp.keys, func(k PasskeyRecord) bool {
		return strings.EqualFold(k.Label, input.Label)
	}) {
		return errcode.REQ006
	}
	key, err := rp.createCredential(step, input)
	if err != nil {
		return err
	}
	encoded, err := encodeCredential(key)
	if err != nil {
		return err
	}
	keyID, err := s.newID()
	if err != nil {
		return err
	}
	if err := rows.CompletePasskeyRegistration(ctx, step.ID, session.ID); err != nil {
		return err
	}
	if err := rows.AdvancePasskeys(ctx, user.ID, user.CredentialGeneration, work.ID{}, len(rp.keys)); err != nil {
		return err
	}
	record := PasskeyRecord{PasskeyInfo: PasskeyInfo{ID: keyID, Label: input.Label}, Credential: encoded}
	return rows.InsertPasskey(ctx, user.ID, user.CredentialGeneration, record, sha256.Sum256(key.ID))
}

func (s *Service) RevokePasskey(ctx context.Context, session ports.HumanSession, origin string, id work.ID, proof ports.StepUpToken) error {
	change := securityChange{action: "revokePasskey", target: id, body: map[string]work.ID{"passkeyId": id}}
	return s.changePasskeys(ctx, session, origin, change, proof, func(ctx context.Context, rows Rows, user User, rp passkeyRP) error {
		if id == (work.ID{}) || !slices.ContainsFunc(rp.keys, func(k PasskeyRecord) bool { return k.ID == id }) {
			return errcode.AUTH003
		}
		return rows.AdvancePasskeys(ctx, user.ID, user.CredentialGeneration, id, len(rp.keys))
	})
}

type securityChange struct {
	action model.Action
	target work.ID
	body   any
}

// Enrolling or removing a factor always consumes a separate, TOTP-only proof
// for this exact body and target. The user's credential generation, key set,
// proof consumption and audit record are committed or rolled back together.
func (s *Service) changePasskeys(ctx context.Context, session ports.HumanSession, origin string, change securityChange, proof ports.StepUpToken,
	apply func(context.Context, Rows, User, passkeyRP) error) error {
	return s.mutate(ctx, change.action, session.Subject, func(ctx context.Context, rows Rows) (model.SubjectID, error) {
		user, err := liveSession(ctx, rows, session, s.clock.Now())
		if err != nil {
			return session.Subject, err
		}
		rp, err := s.passkeyRP(ctx, rows, user, origin)
		if err != nil {
			return user.ID, err
		}
		if err := s.consumeSecurityChange(ctx, rows, session, change, proof); err != nil {
			return user.ID, err
		}
		if err := bumpGeneration(&user); err != nil {
			return user.ID, err
		}
		if err := apply(ctx, rows, user, rp); err != nil {
			return user.ID, err
		}
		return user.ID, rows.UpdateUser(ctx, user)
	})
}

func (s *Service) consumeSecurityChange(ctx context.Context, rows Rows, session ports.HumanSession, change securityChange, proof ports.StepUpToken) error {
	raw, err := json.Marshal(change.body)
	if err != nil {
		return errcode.REQ006
	}
	defer clear(raw)
	digest, err := requestproof.Digest(raw)
	if err != nil {
		return err
	}
	intent := ports.ActionIntent{Action: change.action, Digest: digest, Resource: ports.ScopedResource{
		Scope: model.ScopeRef{InstallationID: s.installation}, Resource: work.ResourceRef{ID: change.target},
	}}
	binding, err := s.stepUpBinding(intent, nil)
	if err != nil {
		return err
	}
	mac, err := s.credentialMAC(stepUpPrefix, proof)
	if err != nil {
		return errcode.AUTH003
	}
	_, err = consumeStepUp(ctx, rows, session, binding, mac, s.clock.Now(), intent)
	return err
}

type passkeyRequest struct {
	origin  string
	options PasskeyOptions
}

func (s *Service) BeginPasskeyStepUp(ctx context.Context, session ports.HumanSession, intent ports.ActionIntent, origin string) (ports.StepUpChallenge, PasskeyOptions, error) {
	if intent.Action == "finishPasskeyRegistration" || intent.Action == "revokePasskey" || intent.Action == "configureOIDC" || origin == "" {
		return ports.StepUpChallenge{}, PasskeyOptions{}, s.reject(ctx, "startStepUp", session.Subject, errcode.AUTH002)
	}
	request := &passkeyRequest{origin: origin}
	step, err := s.beginStepUp(ctx, session, intent, nil, request)
	if err != nil {
		return ports.StepUpChallenge{}, PasskeyOptions{}, err
	}
	return step, request.options, nil
}

func (s *Service) prepareAssertion(ctx context.Context, rows Rows, user User, step *StepUp, request *passkeyRequest) error {
	rp, err := s.passkeyRP(ctx, rows, user, request.origin)
	if err != nil {
		return err
	}
	if len(rp.keys) == 0 {
		return errcode.AUTH003
	}
	_, data, err := rp.auth.BeginLogin(rp.user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return errcode.PLATFORM001
	}
	now := s.clock.Now()
	step.ExpiresAt = minTime(step.ExpiresAt, now.Add(passkeyTTL))
	request.options = rp.options(data.Challenge, step.ExpiresAt.Sub(now))
	return rp.saveSession(step, data, false)
}

func (s *Service) VerifyPasskeyStepUp(ctx context.Context, session ports.HumanSession, id model.ChallengeID, origin string, input PasskeyAssertion) (ports.StepUpToken, error) {
	return s.issueStepUp(ctx, session, id, stepUpFactor{origin: origin, assertion: &input})
}

func (s *Service) verifyAssertion(ctx context.Context, rows Rows, user User, step StepUp, origin string, input PasskeyAssertion) error {
	if step.WebAuthnSession == nil || origin == "" {
		return errcode.AUTH003
	}
	rp, err := s.passkeyRP(ctx, rows, user, origin)
	if err != nil {
		return err
	}
	key, err := rp.validateAssertion(step, input)
	if err != nil {
		return err
	}
	encoded, err := encodeCredential(key)
	if err != nil {
		return err
	}
	for i, credential := range rp.user.credentials {
		if bytes.Equal(credential.ID, key.ID) {
			return rows.UsePasskey(ctx, user.ID, rp.keys[i].ID, encoded)
		}
	}
	return errcode.AUTH003
}
