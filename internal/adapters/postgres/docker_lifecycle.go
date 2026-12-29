package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"slices"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// dockerLifecycle is part of the reviewed effect. A stop binds the exact
// remaining assignments, including their instance ordinals. Resume reserves
// a fresh ordinal even on a host where this image has already been retired.
type dockerLifecycle struct {
	Application work.ID
	Image       work.Digest
	Generation  work.Generation
	Desired     int32
	Stop        bool
	Issued      uint64
	Slots       []dockerLifecycleSlot
}

type dockerLifecycleSlot struct {
	Slot                                         int32
	Assignment, Reservation, Host, Target, Agent work.ID
	Ordinal                                      uint64
	Serving                                      bool
}

func sameDockerLifecycle(a, b *dockerLifecycle) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Application == b.Application && a.Image == b.Image &&
		a.Generation == b.Generation && a.Desired == b.Desired && a.Stop == b.Stop &&
		a.Issued == b.Issued && slices.Equal(a.Slots, b.Slots)
}

func (l *dockerLifecycle) resumeOrdinal() uint64 {
	if l == nil || l.Stop {
		return 0
	}
	return l.Issued + 1
}

func (l *dockerLifecycle) bind(snapshot *deploy.Snapshot) error {
	if l.Image == (work.Digest{}) || snapshot.Desired.Image != l.Image {
		return errcode.PLAN003
	}
	if len(snapshot.Base.Routes) != 0 || len(snapshot.Desired.Routes) != 0 {
		return errcode.WithDetail(errcode.REQ006, "앱의 경로를 먼저 해제한 뒤 정지하거나 재개하세요.")
	}
	if l.Stop {
		// Stopping removes the container's writable layer. Starting the same
		// image again cannot restore those writes.
		i := slices.IndexFunc(snapshot.Steps, func(step deploy.Step) bool { return step.Stage == deploy.Drain })
		if i < 0 {
			return errcode.RUN002
		}
		drain := snapshot.Steps[i]
		drain.MayLoseData, drain.Irreversible, drain.Interrupts = true, true, true
		snapshot.Steps = []deploy.Step{drain}
	}
	for i, step := range snapshot.Steps {
		body, err := json.Marshal(struct {
			Digest    work.Digest
			Lifecycle *dockerLifecycle
		}{step.EffectDigest, l})
		if err != nil {
			return err
		}
		snapshot.Steps[i].EffectDigest = sha256.Sum256(append([]byte("codename/docker-lifecycle/v1\x00"), body...))
	}
	return nil
}

func (db *tenantTx) reviewDockerLifecycle(ctx context.Context, app work.ID, binding *sqlgen.ReadLiveScaleBoundaryRow,
	before, after int32, fence *hierarchyFingerprint) (*dockerLifecycle, error) {
	if binding.Runtime != "docker" || binding.Availability != "replicated" || binding.ServerPin.Valid || binding.Mounted {
		return nil, errcode.WithDetail(errcode.REQ006, "정지와 재개는 볼륨과 서버 고정이 없는 replicated Docker 서비스에서만 지원합니다.")
	}
	placements, err := db.queries.ReadDeployPlacements(ctx, sqlgen.ReadDeployPlacementsParams{
		OrgID: db.org(), ApplicationID: postgresID(app), Ids: []pgtype.UUID{},
	})
	if err != nil {
		return nil, databaseError("could not verify Docker lifecycle placements", err)
	}
	if len(placements) != 1 || placements[0].ID != binding.ID {
		return nil, errcode.WithDetail(errcode.REQ006, "단일 배치 앱만 정지하거나 재개할 수 있습니다.")
	}
	p := placements[0]
	if p.DesiredReplicas != before || p.PGeneration != int64(fence.PlacementGeneration) ||
		p.ActiveRevisionID.Bytes != binding.Revision.Bytes || !p.LastHealthyRevisionID.Valid {
		return nil, errcode.WithDetail(errcode.REQ006, "마지막 정상 리비전과 배치 세대를 확인하세요.")
	}
	var issued int64
	var routed, isolated bool
	err = db.raw.QueryRow(ctx, `
SELECT p.issued_restart_ordinal::bigint, EXISTS (SELECT FROM routes WHERE (org_id,application_id)=($1,$2)),
       (`+isolatedDockerService+`) AND NOT EXISTS (
           SELECT FROM services other WHERE (other.org_id,other.application_id)=($1,$2)
           AND other.id<>service.id AND other.archived_at IS NULL)
FROM placements p
JOIN services service ON (service.org_id,service.id)=(p.org_id,p.service_id)
JOIN revisions revision ON (revision.org_id,revision.application_id,revision.id)=(p.org_id,p.application_id,$4)
WHERE (p.org_id,p.application_id,p.id)=($1,$2,$3)`,
		db.org(), postgresID(app), binding.ID, p.LastHealthyRevisionID).Scan(&issued, &routed, &isolated)
	if err != nil {
		return nil, databaseError("could not verify Docker lifecycle position", err)
	}
	if routed {
		return nil, errcode.WithDetail(errcode.REQ006, "앱의 경로를 먼저 해제한 뒤 정지하거나 재개하세요.")
	}
	if !isolated {
		return nil, errcode.WithDetail(errcode.REQ006, "데이터베이스 연결, Compose, 볼륨 또는 고정 서버가 없는 단일 서비스만 정지하거나 재개할 수 있습니다.")
	}
	if issued < 0 || after > 0 && issued == math.MaxInt64 {
		return nil, errcode.RUN002
	}
	state, err := db.readRolloutSnapshot(ctx, rolloutPosition(db.session.scope.Ref(), app))
	if err != nil {
		return nil, err
	}
	slots, err := db.lifecycleSlots(ctx, app, binding.ID)
	if err != nil {
		return nil, err
	}
	l := &dockerLifecycle{Application: app, Image: state.Placements[p.ID.Bytes].LastHealthy.Digest,
		Generation: fence.PlacementGeneration, Desired: after, Stop: after == 0,
		Issued: uint64(issued), Slots: slots}
	serving, err := l.validate(state, p, binding.ReadyTargets)
	if err != nil {
		return nil, err
	}
	// A retry displays the outstanding work, not the already accepted count.
	fence.Replicas = serving
	binding.Revision = p.LastHealthyRevisionID
	return l, nil
}

func (db *tenantTx) lifecycleSlots(ctx context.Context, app work.ID, placement pgtype.UUID) ([]dockerLifecycleSlot, error) {
	rows, err := db.raw.Query(ctx, `
SELECT a.slot,a.id,a.reservation_id,a.server_id,a.target_id,agent.id
FROM assignments a
LEFT JOIN agents agent ON (agent.org_id,agent.target_id)=(a.org_id,a.target_id)
    AND agent.revoked_at IS NULL AND agent.approved_at IS NOT NULL AND a.placement_id=$3
WHERE (a.org_id,a.application_id)=($1,$2) AND a.retired_at IS NULL ORDER BY a.slot LIMIT 33`,
		db.org(), postgresID(app), placement)
	if err != nil {
		return nil, databaseError("could not read active Docker assignments", err)
	}
	slots, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (dockerLifecycleSlot, error) {
		var assignment, reservation, host, target, agent pgtype.UUID
		var slot dockerLifecycleSlot
		err := row.Scan(&slot.Slot, &assignment, &reservation, &host, &target, &agent)
		slot.Assignment, slot.Reservation, slot.Host, slot.Target, slot.Agent =
			assignment.Bytes, reservation.Bytes, host.Bytes, target.Bytes, agent.Bytes
		return slot, err
	})
	return slots, databaseError("could not decode active Docker assignments", err)
}

func (l *dockerLifecycle) validate(state releases.State, p sqlgen.ReadDeployPlacementsRow, ready int64) (int32, error) {
	run := state.Run
	placement := state.Placements[p.ID.Bytes]
	if l.Stop != (l.Desired == 0) || run == nil || run.Status == releases.Pending || run.Status == releases.EffectUnknown || run.Current != nil ||
		placement.LastHealthy.ID == (work.ID{}) || placement.LastHealthy.ID != p.LastHealthyRevisionID.Bytes ||
		placement.LastHealthy.Digest == (work.Digest{}) || placement.LastHealthy.Digest != l.Image ||
		l.Generation == 0 || l.Generation >= math.MaxInt64 {
		return 0, errcode.WithDetail(errcode.REQ006, "이전 작업이 끝나고 마지막 정상 리비전이 확인되어야 합니다.")
	}
	for id, other := range state.Placements {
		if id != p.ID.Bytes && len(other.Targets) != 0 {
			return 0, errcode.RES002
		}
	}
	if l.Stop {
		if len(l.Slots) == 0 || len(l.Slots) != len(placement.Targets) || p.ActiveRevisionID != p.LastHealthyRevisionID {
			return 0, errcode.WithDetail(errcode.REQ006, "정지할 모든 슬롯에서 마지막 정상 리비전이 실행 중이어야 합니다.")
		}
	} else if !l.validResume(state, p) {
		return 0, errcode.WithDetail(errcode.REQ006, "정지가 완료되어야 재개할 수 있습니다. 실패한 재개는 같은 복제 수로 다시 시도하세요.")
	}
	if l.Desired < 0 || l.Desired > maxInitialDockerReplicas || ready < int64(max(len(l.Slots), int(l.Desired))) {
		return 0, errcode.WithDetail(errcode.REQ006, "계속하려면 각 슬롯에 준비된 Docker 호스트가 필요합니다. 복제본은 최대 32개입니다.")
	}
	return l.checkSlots(placement)
}

func (l *dockerLifecycle) validResume(state releases.State, p sqlgen.ReadDeployPlacementsRow) bool {
	placement := state.Placements[p.ID.Bytes]
	if !state.CanResume(p.ID.Bytes, placement.LastHealthy, l.resumeOrdinal()) || p.ActiveRevisionID.Valid {
		return false
	}
	if p.DesiredReplicas == 0 {
		return len(l.Slots) == 0 && len(placement.Targets) == 0
	}
	return p.DesiredReplicas == l.Desired && (len(l.Slots) == 0 || len(l.Slots) == int(l.Desired)) &&
		(len(placement.Targets) == 0 || len(placement.Targets) == len(l.Slots))
}

func (l *dockerLifecycle) checkSlots(placement releases.PlacementState) (int32, error) {
	var previous, serving int32
	seen := make(map[work.ID]bool)
	hosts := make(map[work.ID]bool)
	for i := range l.Slots {
		slot := &l.Slots[i]
		if slot.Slot <= previous || slot.Slot > maxInitialDockerReplicas || !l.Stop && int(slot.Slot) != i+1 ||
			slot.Assignment == (work.ID{}) || slot.Reservation == (work.ID{}) || slot.Host == (work.ID{}) ||
			slot.Target == (work.ID{}) || slot.Agent == (work.ID{}) || seen[slot.Target] || hosts[slot.Host] {
			return 0, errcode.RES002
		}
		previous, seen[slot.Target], hosts[slot.Host] = slot.Slot, true, true
		current, ok := placement.Targets[slot.Target]
		if !ok && !l.Stop && len(placement.Targets) == 0 {
			// Allocation may have committed before any Prepare was issued.
			continue
		}
		target := current.Target
		if !ok || target.Exclusive || target.Ref.Kind != work.RuntimeDocker || target.Ref.AgentID != slot.Agent ||
			target.Ref.TargetID != slot.Target || target.ResourceID != slot.Assignment || target.HostID != slot.Host ||
			current.AppliedOrdinal > l.Issued || target.Removed || target.RemovalGap != 0 {
			return 0, errcode.RES002
		}
		if l.Stop && len(current.Retained) != 0 {
			return 0, errcode.WithDetail(errcode.REQ006, "이전 작업의 보존 인스턴스를 먼저 정리하세요.")
		}
		if !l.Stop && current.Serving == (releases.Revision{}) {
			continue
		}
		if current.Serving != placement.LastHealthy {
			return 0, errcode.RES002
		}
		slot.Serving, slot.Ordinal = true, current.AppliedOrdinal
		serving++
	}
	return serving, nil
}
