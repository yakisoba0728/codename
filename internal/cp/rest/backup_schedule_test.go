package rest

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestBackupPolicyReportsScheduledBackups(t *testing.T) {
	success := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	later, earlier := success.Add(25*time.Hour), success.Add(-time.Hour)
	policy := func(last *time.Time, attempt ports.ScheduledBackupAttempt) ports.BackupPolicyRecord {
		return ports.BackupPolicyRecord{BackupResourceMeta: ports.BackupResourceMeta{ID: work.ID{1}, Name: "daily",
			Generation: 1, Created: earlier, Updated: earlier}, Destination: work.ID{2}, Schedule: "daily", RetentionDays: 7,
			LastSuccess: last, Scheduled: attempt}
	}
	for _, test := range []struct {
		name   string
		record ports.BackupPolicyRecord
		want   []server.Condition
	}{
		{"before the first backup", policy(nil, ports.ScheduledBackupAttempt{}), nil},
		{"queued first backup", policy(nil, ports.ScheduledBackupAttempt{Phase: "Queued", Observed: &later}), nil},
		{"last success", policy(&success, ports.ScheduledBackupAttempt{Phase: "Succeeded", Observed: &success}), []server.Condition{
			{Type: "BackupSucceeded", Status: server.ConditionStatusTrue, Reason: "Succeeded", LastTransitionTime: success}}},
		{"failed after success", policy(&success, ports.ScheduledBackupAttempt{Phase: "Failed", Code: "WORK002", Observed: &later}), []server.Condition{
			{Type: "BackupSucceeded", Status: server.ConditionStatusTrue, Reason: "Succeeded", LastTransitionTime: success},
			{Type: "ScheduledBackup", Status: server.ConditionStatusFalse, Reason: "Failed", Message: new("WORK002"), LastTransitionTime: later}}},
		{"held without success", policy(nil, ports.ScheduledBackupAttempt{Phase: "Held", Reason: "result-unknown", Observed: &later}), []server.Condition{
			{Type: "ScheduledBackup", Status: server.ConditionStatusFalse, Reason: "Held", Message: new("result-unknown"), LastTransitionTime: later}}},
		// A manual backup that succeeded after the failed scheduled one supersedes it.
		{"failure before a later success", policy(&success, ports.ScheduledBackupAttempt{Phase: "Failed", Code: "WORK002", Observed: &earlier}),
			[]server.Condition{{Type: "BackupSucceeded", Status: server.ConditionStatusTrue, Reason: "Succeeded", LastTransitionTime: success}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			view, _, err := backupPolicyView(model.ScopeRef{InstallationID: work.ID{3}, OrganizationID: work.ID{4}}, test.record)
			if err != nil {
				t.Fatal(err)
			}
			got := view.Status.Conditions
			if len(got) == 0 || got[0].Type != "ControlPlaneBackup" || got[0].Status != server.ConditionStatusTrue ||
				got[0].Reason != "InstallationTarget" || !got[0].LastTransitionTime.Equal(earlier) {
				t.Fatalf("installation backup scope missing: %+v", got)
			}
			got = got[1:]
			if len(got) != len(test.want) {
				t.Fatalf("conditions = %+v, want %+v", got, test.want)
			}
			for i, want := range test.want {
				condition := got[i]
				if condition.Type != want.Type || condition.Status != want.Status || condition.Reason != want.Reason ||
					!condition.LastTransitionTime.Equal(want.LastTransitionTime) ||
					(condition.Message == nil) != (want.Message == nil) || condition.Message != nil && *condition.Message != *want.Message {
					t.Fatalf("condition %d = %+v, want %+v", i, condition, want)
				}
			}
		})
	}
}
