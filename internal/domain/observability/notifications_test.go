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
		{model.OperationHeld, "planAppDeploy", obs.OperationHeld, true},
		{model.OperationHeld, "planReleaseRollback", "example.codename.deployment.held", true},
		{model.OperationHeld, "planBackupVerify", "example.codename.backup.held", true},
		{model.OperationHeld, "planBackupVerify", "example.codename.deployment.held", false},
		{model.OperationHeld, "planRouteSet", "example.codename.route.recovered", false},
		{model.OperationHeld, "planNotificationTest", obs.OperationHeld, false},
		{model.OperationFailed, "planAppDeploy", obs.OperationHeld, false},
		{model.OperationPartiallyApplied, "planBackupCreate", "example.codename.backup.failed", true},
		{model.OperationPartiallyApplied, "planAppDeploy", "example.codename.deployment.recovered", false},
		{model.OperationSucceeded, "planReleaseRollback", "example.codename.deployment.recovered", true},
		{model.OperationSucceeded, "planBackupVerify", "example.codename.backup.recovered", true},
		{model.OperationSucceeded, "planBackupVerify", "example.codename.deployment.recovered", false},
		{model.OperationCancelled, "planReleaseRollback", "example.codename.deployment.recovered", false},
		{model.OperationSucceeded, "planRouteSet", "example.codename.route.recovered", true},
		{model.OperationSucceeded, "planRouteDelete", "example.codename.route.recovered", true},
		{model.OperationFailed, "planRouteSet", "example.codename.route.recovered", false},
		{model.OperationSucceeded, "planRouteSet", "example.codename.deployment.recovered", false},
		{model.OperationFailed, "planRouteSet", "example.codename.deployment.failed", false},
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

func TestRouteEventFamily(t *testing.T) {
	scope := request(t).Target.Scope
	for _, action := range []model.Action{"planRouteSet", "planRouteDelete"} {
		for _, tc := range []struct {
			phase model.OperationPhase
			want  obs.EventType
		}{
			{model.OperationQueued, "example.codename.route.queued"},
			{model.OperationHeld, "example.codename.route.held"},
			{model.OperationSucceeded, "example.codename.route.succeeded"},
			{model.OperationFailed, "example.codename.route.failed"},
			{model.OperationPartiallyApplied, "example.codename.route.failed"},
			{model.OperationCancelled, "example.codename.route.cancelled"},
		} {
			event, err := obs.NewOperationEvent(work.ID{1}, scope, work.ID{2}, now, tc.phase)
			if err != nil {
				t.Fatalf("%s %s: %v", action, tc.phase, err)
			}
			got, ok := event.ForAction(action, tc.want)
			if !ok || got.Type() != tc.want {
				t.Errorf("%s %s as %s: got %q, accepted = %t", action, tc.phase, tc.want, got.Type(), ok)
			}
			if _, ok := event.ForAction(action, "example.codename.deployment."+obs.EventType(tc.want[len("example.codename.route."):])); ok {
				t.Errorf("%s %s accepted a deployment type", action, tc.phase)
			}
			if got, ok := event.ForAction(action, event.Type()); !ok || got.Type() != event.Type() {
				t.Errorf("%s %s lost the generic type", action, tc.phase)
			}
		}
	}
}

func TestRouteEventsStayOutOfOtherFamilies(t *testing.T) {
	scope := request(t).Target.Scope
	event, err := obs.NewOperationEvent(work.ID{1}, scope, work.ID{2}, now, model.OperationFailed)
	if err != nil {
		t.Fatal(err)
	}
	failed := obs.Subscription{Destination: work.ID{3}, Scope: scope, EventTypes: []obs.EventType{"example.codename.deployment.failed"}}
	routed, ok := event.ForAction("planRouteSet", "example.codename.route.failed")
	if !ok {
		t.Fatal("route.failed was refused")
	}
	if _, ok := obs.NotificationFor(routed, failed); ok {
		t.Error("a deployment.failed subscription received route.failed")
	}
	failed.EventTypes = []obs.EventType{"example.codename.route.failed"}
	if _, ok := obs.NotificationFor(routed, failed); !ok {
		t.Error("a route.failed subscription missed route.failed")
	}
}
