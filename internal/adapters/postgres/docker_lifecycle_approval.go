package postgres

import (
	"context"
	"encoding/json"
	"math"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5/pgtype"
)

// decodeScaleLifecycle accepts a zero count only with the destructive Drain
// reviewed for this release. Positive scale plans predate the lifecycle field.
func decodeScaleLifecycle(row sqlgen.LoadScopedHeldDeploymentRow, revision releases.Revision) (deploymentIntent, error) {
	var records []storedDeployment
	input, err := decodeHierarchyInput(deploy.ScaleAction, row.TypedInput)
	if err != nil || json.Unmarshal(row.SanitizedDiff, &records) != nil || len(records) != 1 {
		return deploymentIntent{}, errcode.PLAN003
	}
	intent, review := records[0].Intent, records[0].Review
	if len(intent.Placements) != 1 || intent.Placements[0].Bytes != input.Placement ||
		intent.Revision != revision.ID || intent.Source != nil || review.Desired.Image != revision.Digest {
		return deploymentIntent{}, errcode.PLAN003
	}
	l := intent.Lifecycle
	if l == nil {
		if input.Replicas == 0 {
			return deploymentIntent{}, errcode.PLAN003
		}
		return intent, nil
	}
	if l.Desired != input.Replicas || l.Stop != (input.Replicas == 0) || l.Image != revision.Digest ||
		l.Application != row.SubjectID.Bytes || len(review.Desired.Routes) != 0 || len(review.Base.Routes) != 0 {
		return deploymentIntent{}, errcode.PLAN003
	}
	if l.Stop && (len(l.Slots) == 0 || len(review.Steps) != 1 || review.Risk != model.RiskDestructive ||
		!review.Irreversible || review.Steps[0].Stage != deploy.Drain || !review.Steps[0].Irreversible ||
		!review.Steps[0].Interrupts || !review.Steps[0].MayLoseData || review.Steps[0].Risk != model.RiskDestructive) {
		return deploymentIntent{}, errcode.PLAN003
	}
	return intent, nil
}

func (db *tenantTx) checkDockerLifecycle(ctx context.Context, app work.ID, intent deploymentIntent) error {
	if intent.Lifecycle == nil || intent.Lifecycle.Application != app {
		return errcode.PLAN003
	}
	current, err := db.dockerLifecycleCurrent(ctx, intent)
	if err != nil {
		return err
	}
	if !current {
		return errcode.PLAN003
	}
	return nil
}

// Check the post-apply placement generation under the same approval at
// acceptance, worker reload and effect checks, including held retries.
func (db *tenantTx) dockerLifecycleCurrent(ctx context.Context, intent deploymentIntent) (bool, error) {
	l := intent.Lifecycle
	if l == nil || len(intent.Placements) != 1 || l.Stop != (l.Desired == 0) || l.Desired < 0 ||
		l.Desired > maxInitialDockerReplicas || l.Generation == 0 || l.Generation >= math.MaxInt64 ||
		l.Issued > math.MaxInt64 || !l.Stop && l.Issued == math.MaxInt64 {
		return false, nil
	}
	issued := l.Issued
	if !l.Stop {
		issued = l.resumeOrdinal()
	}
	var current bool
	err := db.raw.QueryRow(ctx, `
SELECT EXISTS (
    SELECT FROM placements p
    JOIN placement_groups g ON (g.org_id,g.id)=(p.org_id,p.group_id)
    JOIN services service ON (service.org_id,service.id)=(p.org_id,p.service_id)
    JOIN revisions revision ON (revision.org_id,revision.application_id,revision.id)=(p.org_id,p.application_id,$7)
    JOIN release_placement_states st ON (st.org_id,st.placement_id)=(p.org_id,p.id)
    JOIN placement_group_grants grant_row ON (grant_row.org_id,grant_row.project_id,grant_row.environment_id,grant_row.group_id)
        =(p.org_id,p.project_id,p.environment_id,p.group_id)
    WHERE (p.org_id,p.application_id,p.id)=($1,$2,$3)
      AND p.generation=$4 AND p.desired_replicas=$5 AND p.issued_restart_ordinal=$6
      AND p.server_pin IS NULL AND p.archived_at IS NULL AND g.runtime='docker'
      AND service.availability='replicated' AND service.archived_at IS NULL AND st.last_healthy_revision_id=$7
      AND (`+isolatedDockerService+`)
      AND NOT EXISTS (SELECT FROM services other WHERE (other.org_id,other.application_id)=($1,$2)
                      AND other.archived_at IS NULL AND other.id<>service.id)
      AND NOT EXISTS (SELECT FROM placements other WHERE (other.org_id,other.application_id)=($1,$2)
                      AND other.archived_at IS NULL AND other.id<>$3)
      AND NOT EXISTS (SELECT FROM service_volume_mounts v WHERE (v.org_id,v.service_id)=(p.org_id,p.service_id))
      AND NOT EXISTS (SELECT FROM routes r WHERE (r.org_id,r.application_id)=($1,$2))
)`, db.org(), postgresID(l.Application), intent.Placements[0], int64(l.Generation+1), l.Desired,
		int64(issued), postgresID(intent.Revision)).Scan(&current)
	return current, databaseError("could not check the approved Docker lifecycle", err)
}

// Stops only lose a prefix of their original assignments on replay. Resume
// uses each already serving instance's applied ordinal and the new ordinal
// on every unserved slot, including a slot reserved by a failed attempt.
func (l *dockerLifecycle) checkApprovedSlots(slots []sqlgen.ReadAssignmentReservationsRow,
	targets []releases.Target, members map[work.ID]uint64) error {
	if !l.validApprovalSize(len(slots), len(targets)) {
		return errcode.PLAN003
	}
	for i, slot := range slots {
		target := targets[i]
		expected := l.resumeOrdinal()
		if len(l.Slots) > 0 {
			approved := l.Slots[len(l.Slots)-len(slots)+i]
			if slot.Slot != approved.Slot || slot.ID.Bytes != approved.Assignment || slot.ReservationID.Bytes != approved.Reservation ||
				slot.ServerID.Bytes != approved.Host || slot.TargetID.Bytes != approved.Target ||
				target.Ref.AgentID != approved.Agent || l.Stop && !approved.Serving {
				return errcode.PLAN003
			}
			if approved.Serving {
				expected = approved.Ordinal
			}
		}
		if ordinal, ok := members[slot.TargetID.Bytes]; !ok || ordinal != expected || target.Removed != l.Stop {
			return errcode.PLAN003
		}
	}
	return nil
}

func (l *dockerLifecycle) validApprovalSize(slots, targets int) bool {
	if slots == 0 || slots != targets {
		return false
	}
	if l.Stop {
		return slots <= len(l.Slots)
	}
	return slots == int(l.Desired) && (len(l.Slots) == 0 || len(l.Slots) == slots)
}

func (db *tenantTx) approvedLifecycleMembers(ctx context.Context, release, placement pgtype.UUID) (map[work.ID]uint64, error) {
	rows, err := db.raw.Query(ctx, `
SELECT m.target_id,m.restart_ordinal::bigint
FROM approved_docker_placement_members m
JOIN placements p ON (p.org_id,p.id)=(m.org_id,m.placement_id)
JOIN placement_groups g ON (g.org_id,g.id,g.generation)=(p.org_id,p.group_id,m.group_generation)
JOIN targets t ON (t.org_id,t.id,t.generation)=(m.org_id,m.target_id,m.target_generation)
JOIN agents a ON (a.org_id,a.id,a.target_id,a.enrollment_generation)=(m.org_id,m.agent_id,m.target_id,m.enrollment_generation)
WHERE (m.org_id,m.operation_id,m.placement_id)=($1,$2,$3)
  AND a.approved_at IS NOT NULL AND a.revoked_at IS NULL AND a.approved_roles=ARRAY['workload']::agent_role[]`,
		db.org(), release, placement)
	if err != nil {
		return nil, databaseError("could not read approved Docker lifecycle targets", err)
	}
	defer rows.Close()
	members := make(map[work.ID]uint64)
	for rows.Next() {
		var id pgtype.UUID
		var ordinal int64
		if err := rows.Scan(&id, &ordinal); err != nil {
			return nil, databaseError("could not decode approved Docker lifecycle targets", err)
		}
		if _, duplicate := members[id.Bytes]; duplicate || ordinal < 0 {
			return nil, errcode.PLAN003
		}
		members[id.Bytes] = uint64(ordinal)
	}
	return members, databaseError("could not read approved Docker lifecycle targets", rows.Err())
}
