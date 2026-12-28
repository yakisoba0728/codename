package postgres

import (
	"context"
	"encoding/json"

	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func (rows *identityRows) operationReclaims(ctx context.Context, org work.ID, op sqlgen.ReadOperationDetailRow,
	phase model.OperationPhase) ([]ports.ReclaimStep, error) {
	steps, err := rows.q.ReadOperationReclaims(ctx, sqlgen.ReadOperationReclaimsParams{
		OrgID: postgresID(org), OperationID: op.ID, ApplicationID: op.ApplicationID,
		FirstStep: work.DockerReclaimStepBase, StepLimit: work.DockerReclaimStepLimit,
	})
	if err != nil {
		return nil, databaseError("could not read the operation's reclaim steps", err)
	}
	var history []ports.ReclaimStep
	for _, row := range steps {
		if step, ok := readReclaimStep(op.ID.Bytes, phase, row); ok {
			history = append(history, step)
		}
	}
	return history, nil
}

// Read only the checkpoint that proposed this exact command. A missing or
// ambiguous legacy creator stays unknown, even if another rollout of the
// application has since prepared the same revision.
func readReclaimStep(operation work.ID, phase model.OperationPhase, row sqlgen.ReadOperationReclaimsRow) (ports.ReclaimStep, bool) {
	var cmd releases.Command
	if json.Unmarshal(row.Command, &cmd) != nil || !cmd.Reclaim || !cmd.Discard ||
		cmd.Token.Phase != releases.Prepare || cmd.Token.OperationID != operation ||
		cmd.Token.Sequence != work.StepNumber(unsignedStepNumber(row.StepNo))+1 || cmd.Retiring.ID == (work.ID{}) {
		return ports.ReclaimStep{}, false
	}
	step := ports.ReclaimStep{Step: cmd.Token.Sequence - 1, Attempt: unsignedStepNumber(row.Attempt),
		Revision: cmd.Retiring.ID, Creator: reclaimCreator(cmd, row.Retained), At: row.OccurredAt.Time}
	if cmd.Token.Target.Kind == work.RuntimeDocker {
		step.Ordinal = &cmd.ReclaimOrdinal
	}
	if row.CompletedAt.Valid {
		step.At = row.CompletedAt.Time
		step.Result = settledReclaimResult(cmd, row)
	} else if !phase.AllowsNewEffect() {
		step.Result = ports.ReclaimUnknown
	} else if cmd.Reissued && cmd.Receipt == nil {
		step.Result = ports.ReclaimReissuing
	} else {
		step.Result = ports.ReclaimPending
	}
	return step, true
}

func reclaimCreator(cmd releases.Command, retained []byte) work.ID {
	var candidates []releases.RetainedInstance
	if json.Unmarshal(retained, &candidates) != nil {
		return work.ID{}
	}
	var creator work.ID
	for _, candidate := range candidates {
		if !candidate.Candidate || !candidate.Is(cmd.Token.Target.Kind, cmd.Retiring, cmd.ReclaimOrdinal) {
			continue
		}
		if candidate.Operation == (work.ID{}) || candidate.Operation == cmd.Token.OperationID ||
			creator != (work.ID{}) && creator != candidate.Operation {
			return work.ID{}
		}
		creator = candidate.Operation
	}
	return creator
}

func settledReclaimResult(cmd releases.Command, row sqlgen.ReadOperationReclaimsRow) ports.ReclaimResult {
	var handled releases.ReclaimedInstance
	if json.Unmarshal(row.Handled, &handled) != nil || handled.Placement != cmd.PlacementID ||
		handled.Target != cmd.Token.Target.TargetID || handled.Revision != cmd.Retiring.ID || handled.Ordinal != cmd.ReclaimOrdinal {
		return ports.ReclaimUnknown
	}
	// Only an unsigned command can be skipped. A missing or mismatched
	// result for signed work must never count as a skip.
	var result releases.Result
	if len(row.Result) > 0 && json.Unmarshal(row.Result, &result) != nil {
		return ports.ReclaimUnknown
	}
	if !row.Signed && result.Token != cmd.Token {
		return ports.ReclaimSkipped
	}
	if !row.Signed || result.Token != cmd.Token {
		return ports.ReclaimUnknown
	}
	switch result.Effect {
	case releases.Succeeded:
		return ports.ReclaimSucceeded
	case releases.Failed:
		if result.Completed {
			return ports.ReclaimFailed
		}
		return ports.ReclaimRejected
	case releases.Unknown:
	}
	return ports.ReclaimUnknown
}
