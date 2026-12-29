package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// ExerciseEmergencyLogin checks both interactive and JSON login without an actual identity provider.
func ExerciseEmergencyLogin(t *testing.T, api client.ClientInterface) {
	t.Helper()
	var log bytes.Buffer
	s := &session{Options: Options{Stderr: &log}, language: "en"}
	cmd := &cobra.Command{}
	cmd.Flags().Bool("recovery-code", true, "")
	read := func(string) (string, error) {
		t.Fatal("prompted for recovery code on an emergency login")
		return "", nil
	}
	check := func(err error) {
		t.Helper()
		var f *failure
		if !errors.As(err, &f) || f.code != errcode.CLI001 || f.text != "auth.emergency" {
			t.Fatalf("expected an emergency sign-in hint, got %v", err)
		}
	}
	check(s.login(t.Context(), cmd, api, SavedContext{}, Connection{}, "owner", "test-password", read, nil))
	input := []byte(`{"account":"owner","password":"test-password","recoveryCode":"test-code"}`)
	_, err := s.loginJSON(t.Context(), api, input, nil)
	check(err)
	if log.Len() != 0 {
		t.Fatal("unexpected output before failure")
	}
	challenge := client.MFAChallenge{EmergencyLogin: new(true), ChallengeToken: "never-print-this"}
	if err := s.checkEmergencyLogin(challenge, false); err != nil || !strings.Contains(log.String(), "TOTP") || strings.Contains(log.String(), challenge.ChallengeToken) {
		t.Fatal("missing or unsafe emergency login notice")
	}
	log.Reset()
	if err := s.checkEmergencyLogin(client.MFAChallenge{}, true); err != nil || log.Len() != 0 {
		t.Fatal("regular password login changed")
	}
}
