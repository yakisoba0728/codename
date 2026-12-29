package identity

import (
	"context"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

type LocalAccountProof struct {
	Administrator, NewAccount secretvalue.Value
}

type localAccountRows interface {
	CreateLocalAccount(context.Context, model.SubjectID, User, []work.Digest) error
}

// RegisterLocalAccount is a terminal-only ceremony following the existing
// administrator's BeginLogin. Both TOTP checks, challenge consumption, account
// creation and audit must commit together. No session or membership is issued.
func (s *Service) RegisterLocalAccount(ctx context.Context, challenge secretvalue.Value, account string, password secretvalue.Value,
	confirm func(secretvalue.Value) (LocalAccountProof, error)) (BootstrapResult, error) {
	const action = "registerLocalAccount"
	if !validAccount(account) || confirm == nil {
		return BootstrapResult{}, errcode.REQ006
	}
	mac, err := s.credentialMAC(loginPrefix, challenge)
	if err != nil {
		return BootstrapResult{}, s.reject(ctx, action, model.SubjectID{}, err)
	}
	user, uri, err := s.newMFAUser(ctx, account, password)
	if err != nil {
		return BootstrapResult{}, err
	}
	defer uri.Destroy()
	proof, err := confirm(uri)
	defer proof.Administrator.Destroy()
	defer proof.NewAccount.Destroy()
	if err != nil {
		return BootstrapResult{}, err
	}
	result, codes := s.accountRecovery(user.ID)
	err = s.mutate(ctx, action, model.SubjectID{}, func(ctx context.Context, rows Rows) (model.SubjectID, error) {
		writer, ok := rows.(localAccountRows)
		if !ok {
			return model.SubjectID{}, errcode.AUTH002
		}
		var operator Session
		if err := s.completeLogin(ctx, rows, &operator, mac, TOTP, proof.Administrator); err != nil {
			return model.SubjectID{}, err
		}
		step, err := s.totpStep(user, proof.NewAccount, s.clock.Now())
		if err != nil {
			return operator.Subject, err
		}
		user.LastTOTPStep = step
		if err := writer.CreateLocalAccount(ctx, operator.Subject, user, codes); err != nil {
			return operator.Subject, err
		}
		return operator.Subject, s.record(ctx, rows, user.ID, "localAccountCreated", "")
	})
	if err != nil {
		for _, code := range result.RecoveryCodes {
			code.Destroy()
		}
		return BootstrapResult{}, err
	}
	return result, nil
}
