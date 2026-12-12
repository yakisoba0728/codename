package secrets

import (
	"bytes"
	"testing"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestNotificationCredentialBinding(t *testing.T) {
	s := testStore(t, "notification")
	value := secretvalue.New([]byte("fixture-notification"))
	defer value.Destroy()
	intent := ports.SecretStageIntent{Plan: s.rows.intent.Plan, Stage: s.rows.intent.Value, Version: s.rows.promote.Version}
	sealed := checked(SealApprovedVersionStage(s.writer.keys, s.writer.mac, intent, value))
	scope := intent.Plan.Scope
	var borrowed secretvalue.Value
	use := func(v secretvalue.Value) error {
		borrowed = v
		return v.Reveal(func(raw []byte) error {
			if !bytes.Equal(raw, []byte("fixture-notification")) {
				t.Fatal("wrong credential")
			}
			return nil
		})
	}
	wantError(t, s.worker.keys.WithNotificationCredential(scope, intent.Version, sealed.Payload, use), nil)
	wantError(t, borrowed.Reveal(func([]byte) error { return nil }), secretvalue.ErrUnavailable)
	scope.ProjectID = work.ID{9}
	wantError(t, s.worker.keys.WithNotificationCredential(scope, intent.Version, sealed.Payload, use), ErrBinding)
	scope = intent.Plan.Scope
	intent.Version.Purpose = "registry-pull"
	wantError(t, s.worker.keys.WithNotificationCredential(scope, intent.Version, sealed.Payload, use), ErrBinding)
}
