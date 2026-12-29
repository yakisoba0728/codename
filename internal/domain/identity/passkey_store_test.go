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

func (r *rows) PasskeyOrigin(_ context.Context, id model.SubjectID) (string, error) {
	if id != r.user.ID {
		return "", errcode.AUTH002
	}
	return r.passkeyOrigin, nil
}

func (r *rows) ActivePasskeys(_ context.Context, id model.SubjectID) ([]identity.PasskeyRecord, error) {
	if id != r.user.ID || r.passkeyGeneration != r.user.CredentialGeneration {
		return nil, nil
	}
	return slices.Clone(r.passkeys), nil
}

func (r *rows) AdvancePasskeys(_ context.Context, id model.SubjectID, next work.Generation, revoke work.ID, count int) error {
	if r.passkeyGeneration != r.user.CredentialGeneration {
		r.passkeys = nil
	}
	if id != r.user.ID || len(r.passkeys) != count || r.user.CredentialGeneration+1 != next {
		return errcode.AUTH003
	}
	r.passkeyGeneration = next
	r.passkeys = slices.DeleteFunc(r.passkeys, func(key identity.PasskeyRecord) bool { return key.ID == revoke })
	return nil
}

func (r *rows) InsertPasskey(_ context.Context, id model.SubjectID, next work.Generation, row identity.PasskeyRecord, _ work.Digest) error {
	if id != r.user.ID || next != r.passkeyGeneration {
		return errcode.AUTH003
	}
	row.CreatedAt = time.Now()
	r.passkeys = append(r.passkeys, row)
	return nil
}

func (r *rows) UsePasskey(_ context.Context, user model.SubjectID, id work.ID, credential []byte) error {
	for i, key := range r.passkeys {
		if user == r.user.ID && key.ID == id {
			r.passkeys[i].Credential = credential
			r.passkeys[i].LastUsedAt = time.Now()
			return nil
		}
	}
	return errcode.AUTH003
}

func (r *rows) CompletePasskeyRegistration(_ context.Context, id model.ChallengeID, session work.ID) error {
	if step := r.steps[id]; step.SessionID != session || len(step.WebAuthnSession) == 0 {
		return errcode.AUTH003
	}
	delete(r.steps, id)
	return nil
}
