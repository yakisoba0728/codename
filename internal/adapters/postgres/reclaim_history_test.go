package postgres

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5/pgtype"
)

func reclaimJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func historyCommand() releases.Command {
	return releases.Command{
		Token: releases.Token{OperationID: work.ID{1}, Sequence: work.DockerReclaimStepBase + 1, Phase: releases.Prepare,
			Target: work.TargetRef{TargetID: work.ID{2}, Kind: work.RuntimeDocker}},
		PlacementID: work.ID{3}, Discard: true, Reclaim: true, ReclaimOrdinal: 7,
		Retiring: releases.Revision{ID: work.ID{4}, Digest: work.Digest{5}},
	}
}

func TestReclaimCreatorRequiresTheExactRetainedInstance(t *testing.T) {
	cmd := historyCommand()
	match := releases.Instance(cmd.Retiring, cmd.ReclaimOrdinal)
	match.Operation, match.Candidate = work.ID{6}, true
	other := releases.Instance(cmd.Retiring, 8)
	other.Operation, other.Candidate = work.ID{7}, true
	legacy, stopped, conflict, noID := match, match, match, match
	legacy.RestartOrdinal, stopped.Candidate, conflict.Operation, noID.Operation = nil, false, other.Operation, work.ID{}
	for _, tc := range []struct {
		name string
		kept []releases.RetainedInstance
		want work.ID
	}{
		{"another ordinal", []releases.RetainedInstance{other, match}, match.Operation},
		{"legacy and previously serving", []releases.RetainedInstance{legacy, stopped}, work.ID{}},
		{"ambiguous operation", []releases.RetainedInstance{match, conflict}, work.ID{}},
		{"missing operation", []releases.RetainedInstance{noID}, work.ID{}},
	} {
		if got := reclaimCreator(cmd, reclaimJSON(t, tc.kept)); got != tc.want {
			t.Errorf("%s: creator = %s, want %s", tc.name, got, tc.want)
		}
	}
	cmd.Token.Target.Kind = work.RuntimeKubernetes
	if got := reclaimCreator(cmd, reclaimJSON(t, []releases.RetainedInstance{legacy})); got != match.Operation {
		t.Fatalf("Kubernetes must identify its candidate by revision: %s", got)
	}
}

func TestReclaimHistoryRequiresMatchingCommandAndSettlement(t *testing.T) {
	cmd := historyCommand()
	op := cmd.Token.OperationID
	issued := pgtype.Timestamptz{Time: time.Unix(1, 0), Valid: true}
	done := pgtype.Timestamptz{Time: time.Unix(2, 0), Valid: true}
	row := sqlgen.ReadOperationReclaimsRow{Command: reclaimJSON(t, cmd), StepNo: work.DockerReclaimStepBase, Attempt: 1, OccurredAt: issued}
	if _, ok := readReclaimStep(work.ID{8}, model.OperationPrepare, row); ok {
		t.Fatal("a checkpoint from another operation was attributed to this step")
	}
	if step, ok := readReclaimStep(op, model.OperationPrepare, row); !ok || step.Result != ports.ReclaimPending ||
		step.Ordinal == nil || *step.Ordinal != 7 || step.At != issued.Time {
		t.Fatalf("pending reclaim = %+v", step)
	}
	cmd.Reissued = true
	row.Command = reclaimJSON(t, cmd)
	if step, _ := readReclaimStep(op, model.OperationQueued, row); step.Result != ports.ReclaimReissuing {
		t.Fatalf("reissue = %+v", step)
	}
	if step, _ := readReclaimStep(op, model.OperationHeld, row); step.Result != ports.ReclaimUnknown {
		t.Fatalf("held = %+v", step)
	}
	row.Attempt, row.CompletedAt = 2, done
	row.Handled = reclaimJSON(t, releases.ReclaimedInstance{Placement: cmd.PlacementID,
		Target: cmd.Token.Target.TargetID, Revision: cmd.Retiring.ID, Ordinal: cmd.ReclaimOrdinal})
	previous := cmd.Token
	previous.Sequence--
	row.Result = reclaimJSON(t, releases.Result{Token: previous, Effect: releases.Succeeded})
	if step, _ := readReclaimStep(op, model.OperationFailed, row); step.Result != ports.ReclaimSkipped {
		t.Fatalf("a skip inherited a previous success: %+v", step)
	}
	row.Signed = true
	if step, _ := readReclaimStep(op, model.OperationFailed, row); step.Result != ports.ReclaimUnknown {
		t.Fatalf("signed work with no matching result = %+v", step)
	}
	row.Result = reclaimJSON(t, releases.Result{Token: cmd.Token, Effect: releases.Succeeded, Completed: true})
	if step, _ := readReclaimStep(op, model.OperationFailed, row); step.Result != ports.ReclaimSucceeded ||
		step.At != done.Time || step.Attempt != 2 {
		t.Fatalf("successful reclaim in a failed operation = %+v", step)
	}
	row.Handled = nil
	if step, _ := readReclaimStep(op, model.OperationFailed, row); step.Result != ports.ReclaimUnknown {
		t.Fatalf("unmatched settlement = %+v", step)
	}
}
