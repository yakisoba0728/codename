package observability_test

import (
	"testing"

	obs "github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestNotificationActionAndPhase(t *testing.T) {
	scope := request(t).Target.Scope
	for _, tc := range []struct {
		phase  model.OperationPhase
		action model.Action
		kind   obs.EventType
		want   bool
	}{
		{model.OperationPartiallyApplied, "planAppDeploy", obs.OperationFailed, true},
		{model.OperationPartiallyApplied, "planBackupCreate", "example.codename.backup.failed", true},
		{model.OperationPartiallyApplied, "planAppDeploy", "example.codename.deployment.recovered", false},
		{model.OperationSucceeded, "planReleaseRollback", "example.codename.deployment.recovered", true},
		{model.OperationSucceeded, "planBackupVerify", "example.codename.backup.recovered", true},
		{model.OperationSucceeded, "planBackupVerify", "example.codename.deployment.recovered", false},
		{model.OperationCancelled, "planReleaseRollback", "example.codename.deployment.recovered", false},
		{model.OperationQueued, "planNotificationTest", obs.OperationQueued, false},
		{model.OperationFailed, "planNotificationSet", obs.OperationFailed, false},
	} {
		event, err := obs.NewOperationEvent(work.ID{1}, scope, work.ID{2}, now, tc.phase)
		if err != nil {
			t.Fatalf("%s: %v", tc.phase, err)
		}
		got, ok := event.ForAction(tc.action, tc.kind)
		if ok != tc.want || ok && (got.Type() != tc.kind || got.Operation() != event.Operation() || got.ID() != event.ID()) {
			t.Errorf("%s %s as %s: got %+v, accepted = %t", tc.action, tc.phase, tc.kind, got, ok)
		}
	}
}
