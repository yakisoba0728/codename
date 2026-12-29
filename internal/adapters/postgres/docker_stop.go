package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/jackc/pgx/v5/pgtype"
)

// A stop does not have a successful Shift to prove progress. Require one
// node-confirmed retirement per reviewed target and no remaining assignment
// or reservation, in the same transaction as the final receipt.
func (db *tenantTx) confirmDockerStop(ctx context.Context, args sqlgen.VerifyRolloutReleaseParams, state releases.State) error {
	if !stoppedRollout(state) || state.Run.Plan.OperationID != args.ID.Bytes {
		return errcode.WORK001
	}
	deployment := state.Run.Plan.Deployments[0]
	assignments := make([]pgtype.UUID, len(deployment.Targets))
	for i, target := range deployment.Targets {
		assignments[i] = postgresID(target.ResourceID)
	}
	var confirmed bool
	err := db.raw.QueryRow(ctx, `
SELECT EXISTS (
    SELECT FROM placements p
    JOIN operations o ON (o.org_id,o.subject_id,o.release_id)=(p.org_id,p.application_id,$3)
    WHERE (p.org_id,p.application_id,p.id)=($1,$2,$4) AND p.desired_replicas=0
      AND o.id=$3 AND o.action='planAppScale'
      AND NOT EXISTS (SELECT FROM routes r WHERE (r.org_id,r.application_id)=($1,$2))
      AND NOT EXISTS (
          SELECT FROM assignments a
          JOIN runtime_reservations reservation ON (reservation.org_id,reservation.id)=(a.org_id,a.reservation_id)
          WHERE (a.org_id,a.application_id)=($1,$2) AND (a.retired_at IS NULL OR reservation.released_at IS NULL)
      )
      AND NOT EXISTS (
          SELECT FROM unnest($5::uuid[]) expected(id)
          WHERE NOT EXISTS (
              SELECT FROM assignments a
              JOIN work_receipts receipt ON (receipt.org_id,receipt.operation_id,receipt.target_id,receipt.step_no)
                  =(a.org_id,o.id,a.target_id,a.slot-1)
              JOIN step_signing_intents intent ON (intent.org_id,intent.operation_id,intent.step_no,intent.sequence_no)
                  =(receipt.org_id,receipt.operation_id,receipt.step_no,receipt.sequence_no)
              WHERE (a.org_id,a.application_id,a.placement_id,a.id)=($1,$2,$4,expected.id)
                AND a.retired_at IS NOT NULL AND receipt.phase='Completed' AND receipt.result_code IS NULL
                AND intent.authorized_action='RetireRevision' AND intent.work_digest=receipt.work_digest
          )
      )
)`, args.OrgID, args.ApplicationID, args.ID, postgresID(deployment.PlacementID), assignments).Scan(&confirmed)
	if err != nil {
		return databaseError("could not confirm the Docker stop receipts", err)
	}
	if !confirmed {
		return errcode.WORK001
	}
	return nil
}

func stoppedRollout(state releases.State) bool {
	run := state.Run
	if run == nil || !run.Plan.Stop || run.Plan.Resume || run.Plan.Restart || run.Plan.Rollback ||
		run.Current != nil || run.Status != releases.Successful || len(run.Plan.Deployments) != 1 {
		return false
	}
	deployment := run.Plan.Deployments[0]
	placement, present := state.Placements[deployment.PlacementID]
	if !present || placement.LastHealthy != deployment.Revision || len(deployment.Targets) == 0 ||
		len(deployment.Targets) != len(run.Results) || len(deployment.Targets) != len(run.Progress) {
		return false
	}
	for _, p := range state.Placements {
		if len(p.Targets) != 0 {
			return false
		}
	}
	for i, target := range deployment.Targets {
		result := run.Results[i]
		progress := run.Progress[i]
		if !target.Removed || result.Effect != releases.Succeeded || result.Token.Phase != releases.Drain ||
			progress.Target != target.Ref || progress.PlacementID != deployment.PlacementID ||
			progress.Phase != releases.Drain || progress.Effect != releases.Succeeded ||
			result.Token.OperationID != run.Plan.OperationID || result.Token.Target != target.Ref || result.Token.Resource.ID != target.ResourceID {
			return false
		}
	}
	return true
}
