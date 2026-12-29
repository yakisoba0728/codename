package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/testkit/passkey"
)

type passkeyHTTPStore struct {
	*webStore
	steps map[model.ChallengeID]identity.StepUp
	key   identity.PasskeyRecord
}

func (s *passkeyHTTPStore) InIdentityTx(ctx context.Context, _ work.ID, fn func(context.Context, identity.Rows) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(ctx, s)
}

func (s *passkeyHTTPStore) Session(_ context.Context, id work.ID) (identity.Session, error) {
	for _, session := range s.sessions {
		if session.ID == id {
			return session, nil
		}
	}
	return identity.Session{}, nil
}

func (s *passkeyHTTPStore) PasskeyOrigin(context.Context, model.SubjectID) (string, error) {
	return webOrigin, nil
}

func (s *passkeyHTTPStore) ActivePasskeys(context.Context, model.SubjectID) ([]identity.PasskeyRecord, error) {
	return []identity.PasskeyRecord{s.key}, nil
}

func (s *passkeyHTTPStore) InsertStepUp(_ context.Context, step identity.StepUp) error {
	s.steps[step.ID] = step
	return nil
}

func (s *passkeyHTTPStore) VerifyStepUp(ctx context.Context, step identity.StepUp) error {
	return s.InsertStepUp(ctx, step)
}

func (s *passkeyHTTPStore) StepUp(_ context.Context, id model.ChallengeID) (identity.StepUp, error) {
	return s.steps[id], nil
}

func (s *passkeyHTTPStore) StepUpByMAC(context.Context, work.Digest) (identity.StepUp, error) {
	return identity.StepUp{}, nil
}

func (s *passkeyHTTPStore) UsePasskey(_ context.Context, subject model.SubjectID, id work.ID, encoded []byte) error {
	if subject != s.user.ID || id != s.key.ID {
		return errcode.AUTH003
	}
	s.key.Credential, s.key.LastUsedAt = encoded, time.Now()
	return nil
}

func passkeyHandler(t *testing.T, device *passkey.Device) http.Handler {
	t.Helper()
	installation := work.ID{3}
	operator := mustValue(model.NewInstallAction(installation,
		mustValue(model.NewSubject(model.SubjectID(installation), model.SubjectHuman)), model.InstallBootstrap))
	material := [32]byte{9}
	key := secretvalue.New(material[:])
	defer key.Destroy()
	store := &passkeyHTTPStore{webStore: newWebStore(), steps: map[model.ChallengeID]identity.StepUp{},
		key: identity.PasskeyRecord{PasskeyInfo: identity.PasskeyInfo{ID: mustValue((id.Random{}).New()), Label: "Office", CreatedAt: time.Now()}, Credential: device.PublicRecord(t)}}
	service := mustValue(identity.New(store, clock.Real{}, id.Random{}, installation, key))
	deps := IdentityDependencies(service, webBackend{}, operator, func(context.Context) (AccessState, error) { return AccessState{}, nil })
	deps.RequestAudit = &webAudit{}
	return mustValue(New(t.Context(), Config{ManagementOrigin: webOrigin, AccessProfile: "local"}, deps)).management
}

func TestPasskeyOnlyOnManagementCookieWithCSRF(t *testing.T) {
	device := passkey.New(t)
	api := passkeyHandler(t, device)
	bearer := bearerLogin(t, api)
	cookie, csrf := webLogin(t, api, webOrigin)
	auth := http.Header{"Authorization": {"Bearer " + bearer}}
	const list = "/api/v1/auth/passkeys"
	const register = list + "/registration"
	expectProblem(t, serve(t, api, webOrigin, "GET", list, "", auth), errcode.AUTH001)
	expectProblem(t, serve(t, api, webOrigin, "POST", register, "{}", auth), errcode.AUTH001)
	expectProblem(t, serve(t, api, webOrigin, "POST", register, "{}", browserWrite(cookie, "", webOrigin)), errcode.AUTH002)
	expectProblem(t, serve(t, api, webOrigin, "POST", register, "{}", browserWrite(cookie, csrf, movedOrigin)), errcode.AUTH002)
	header := browserWrite(cookie, csrf, webOrigin)
	w := serve(t, api, webOrigin, "GET", list, "", header)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Office") || strings.Contains(w.Body.String(), device.ID()) ||
		strings.Contains(w.Body.String(), "publicKey") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected passkey inventory status %d", w.Code)
	}
	w = serve(t, api, webOrigin, "POST", register, "{}", header)
	var options server.PasskeyRegistrationChallenge
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &options) != nil || options.UserVerification != "required" ||
		options.RpId != "manage.example.test" || len(options.ExcludeCredentialIds) != 1 ||
		options.ExcludeCredentialIds[0] != device.ID() || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected passkey creation status %d", w.Code)
	}
	credential := passkey.New(t).Create(t, webOrigin, options.RpId, options.Challenge)
	body := mustValue(json.Marshal(map[string]any{"registrationId": options.RegistrationId, "label": "Laptop",
		"credentialId": credential.CredentialID, "clientDataJSON": credential.ClientDataJSON, "attestationObject": credential.AttestationObject}))
	header.Set("Codename-Step-Up", strings.Repeat("A", 43))
	expectProblem(t, serve(t, api, webOrigin, "POST", register+"/verify", string(body), header), errcode.AUTH003)
	expectProblem(t, serve(t, api, webOrigin, "POST", list+"/revoke", `{"passkeyId":"00000000-0000-4000-8000-000000000011"}`, header), errcode.AUTH003)
}

func TestPasskeyStepUpThroughStrictRouter(t *testing.T) {
	device := passkey.New(t)
	api := passkeyHandler(t, device)
	bearer := bearerLogin(t, api)
	cookie, csrf := webLogin(t, api, webOrigin)
	const path = "/api/v1/auth/step-up/"
	header := browserWrite(cookie, csrf, webOrigin)
	intent := `{"method":"passkey","operation":"applyChangePlan","orgRef":"00000000-0000-4000-8000-000000000015","targetRef":"00000000-0000-4000-8000-000000000012","requestDigest":"sha256:` + strings.Repeat("a", 64) + `"}`
	expectProblem(t, serve(t, api, webOrigin, "POST", path+"challenge", intent, http.Header{"Authorization": {"Bearer " + bearer}}), errcode.AUTH002)
	w := serve(t, api, webOrigin, "POST", path+"challenge", intent, header)
	var challenge server.StepUpChallenge
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &challenge) != nil || challenge.Passkey == nil || challenge.Passkey.UserVerification != "required" ||
		len(challenge.Passkey.AllowCredentialIds) != 1 || challenge.Passkey.AllowCredentialIds[0] != device.ID() {
		t.Fatalf("unexpected passkey request status %d", w.Code)
	}
	data := challenge.Passkey
	response := device.Get(t, webOrigin, data.RpId, data.Challenge, "", 1)
	input := map[string]any{"challengeId": challenge.ChallengeId, "passkey": response}
	input["totp"] = "123456"
	if got := serve(t, api, webOrigin, "POST", path+"verify", string(mustValue(json.Marshal(input))), header); got.Code < 400 {
		t.Fatal("accepted mixed credentials")
	}
	delete(input, "totp")
	w = serve(t, api, webOrigin, "POST", path+"verify", string(mustValue(json.Marshal(input))), header)
	var proof server.StepUpProofIssued
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &proof) != nil || len(proof.Proof) != 43 || w.Header().Get("Cache-Control") != "no-store" ||
		strings.Contains(w.Body.String(), response.Signature) {
		t.Fatalf("invalid proof response status %d", w.Code)
	}
	expectProblem(t, serve(t, api, webOrigin, "POST", path+"verify", string(mustValue(json.Marshal(input))), header), errcode.AUTH003)
}
