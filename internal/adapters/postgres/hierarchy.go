package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"iter"
	"maps"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *IdentityStore) MemberOrganizations(ctx context.Context, principal ports.Principal) (result []work.ID, err error) {
	if principal.Kind() != model.SubjectHuman {
		return nil, errcode.AUTH002
	}
	err = s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(rows *identityRows) error {
		id := postgresID(work.ID(principal.ID()))
		if err := rows.q.BindIdentitySubject(ctx, id); err != nil {
			return lookupError(err)
		}
		orgs, err := rows.q.ListMemberOrganizations(ctx, id)
		result = slices.Grow(result, len(orgs))
		for _, org := range orgs {
			result = append(result, org.Bytes)
		}
		return lookupError(err)
	})
	return result, err
}

func (s *IdentityStore) ReadHierarchy(ctx context.Context, input ports.HierarchyQuery) (result []ports.HierarchyRecord, err error) {
	err = s.readOrganization(ctx, input.Scope, func(q *sqlgen.Queries) error {
		if err := checkHierarchyParent(ctx, q, input.Scope); err != nil {
			return err
		}
		var err error
		result, err = readHierarchy(ctx, q, input)
		if err == nil && input.ID != (work.ID{}) && len(result) == 0 {
			return errcode.RES001
		}
		return err
	})
	return result, err
}

func (s *IdentityStore) readOrganization(ctx context.Context, scope model.ScopeRef, read func(*sqlgen.Queries) error) error {
	if scope.InstallationID != s.installation || scope.OrganizationID == (work.ID{}) {
		return errcode.RES001
	}
	return s.store.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		q := sqlgen.New(tx)
		// Both IDs are known before the first read. Bind the same two
		// transaction-local settings together without changing the login role.
		if err := q.BindWorkerScope(ctx, sqlgen.BindWorkerScopeParams{
			OrgID: postgresID(scope.OrganizationID), InstallationID: postgresID(s.installation),
		}); err != nil {
			return databaseError("could not bind organization read scope", err)
		}
		return read(q)
	})
}

func checkHierarchyParent(ctx context.Context, q *sqlgen.Queries, scope model.ScopeRef) error {
	if scope.ProjectID == (work.ID{}) {
		return nil
	}
	found, err := q.CheckHierarchyParent(ctx, sqlgen.CheckHierarchyParentParams{
		OrgID: postgresID(scope.OrganizationID), ProjectID: postgresID(scope.ProjectID), EnvironmentID: postgresID(scope.EnvironmentID),
	})
	if err == nil && !found {
		return errcode.RES001
	}
	return lookupError(err)
}

func readHierarchy(ctx context.Context, q *sqlgen.Queries, input ports.HierarchyQuery) ([]ports.HierarchyRecord, error) {
	ref := input.Scope
	org, project := postgresID(ref.OrganizationID), postgresID(ref.ProjectID)
	id, after := postgresID(input.ID), postgresID(input.After)
	var result []ports.HierarchyRecord
	switch input.Kind {
	case "Organization":
		row, err := q.ReadHierarchyOrganization(ctx, sqlgen.ReadHierarchyOrganizationParams{InstallationID: postgresID(ref.InstallationID), OrgID: org})
		if err != nil {
			return nil, unknownOperation(err)
		}
		return []ports.HierarchyRecord{{ID: row.ID.Bytes, Name: row.Name, Generation: row.Generation,
			Version: row.Version, AIWriteDisabled: row.AiWriteDisabled,
			CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time}}, nil
	case "Project":
		rows, err := q.ReadHierarchyProjects(ctx, sqlgen.ReadHierarchyProjectsParams{OrgID: org, ID: id, AfterID: after, PageLimit: input.Limit})
		if err != nil {
			return nil, lookupError(err)
		}
		result = slices.Grow(result, len(rows))
		for _, row := range rows {
			result = append(result, ports.HierarchyRecord{ID: row.ID.Bytes, Name: row.Name, Generation: row.Generation,
				Version: row.Generation, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time})
		}
	case "Environment":
		rows, err := q.ReadHierarchyEnvironments(ctx, sqlgen.ReadHierarchyEnvironmentsParams{OrgID: org, ProjectID: project, ID: id, AfterID: after, PageLimit: input.Limit})
		if err != nil {
			return nil, lookupError(err)
		}
		result = slices.Grow(result, len(rows))
		for _, row := range rows {
			result = append(result, ports.HierarchyRecord{ID: row.ID.Bytes, Name: row.Name, Generation: row.Generation,
				Version: row.Version, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
				Protected: row.Protected, MutableKeys: row.MutableKeys, ConfirmationRisks: row.ConfirmationRisks})
		}
	case "Application":
		return readHierarchyApplications(ctx, q, input)
	default:
		return nil, errcode.REQ006
	}
	return result, nil
}

func readHierarchyApplications(ctx context.Context, q *sqlgen.Queries, input ports.HierarchyQuery) ([]ports.HierarchyRecord, error) {
	ref := input.Scope
	var result []ports.HierarchyRecord
	rows, err := q.ReadHierarchyApplications(ctx, sqlgen.ReadHierarchyApplicationsParams{
		OrgID: postgresID(ref.OrganizationID), ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID), ID: postgresID(input.ID), AfterID: postgresID(input.After), PageLimit: input.Limit,
	})
	if err != nil {
		return nil, lookupError(err)
	}
	result = slices.Grow(result, len(rows))
	for _, row := range rows {
		record := ports.HierarchyRecord{ID: row.ID.Bytes, Name: row.Name, Generation: row.Generation,
			Version: row.Version, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time, Spec: row.Spec, Phase: row.Phase, ObservedGeneration: row.ObservedGeneration}
		record.PreviewGroup = row.PreviewGroup
		if row.TriggerSha != "" {
			record.GitTrigger = &ports.ApplicationGitTrigger{
				Commit: row.TriggerSha, Deferred: row.TriggerDeferred,
				Operation: row.TriggerOperationID.Bytes, Phase: model.OperationPhase(row.TriggerPhase),
			}
		}
		if len(row.PlacementNames) != len(row.PlacementIds) {
			return nil, databaseError("could not read application placements", errors.New("placement names and IDs differ in length"))
		}
		if len(row.PlacementNames) != 0 {
			record.Placements = make(map[string]work.ID, len(row.PlacementNames))
			for i, name := range row.PlacementNames {
				record.Placements[name] = row.PlacementIds[i].Bytes
			}
		}
		if len(row.RetainedCheckpoint) != 0 {
			var state releases.State
			if err := json.Unmarshal(row.RetainedCheckpoint, &state); err != nil {
				return nil, databaseError("could not read rollout checkpoint", err)
			}
			record.Retained, record.RetainedAt = retainedCandidates(state)
		}
		result = append(result, record)
	}
	if err := readDockerServices(ctx, q, ref, result); err != nil {
		return nil, err
	}
	return result, nil
}

func readDockerServices(ctx context.Context, q *sqlgen.Queries, ref model.ScopeRef, apps []ports.HierarchyRecord) error {
	var ids []pgtype.UUID
	var byID map[work.ID]*ports.HierarchyRecord
	for i := range apps {
		// The service query joins the same unarchived placements in this snapshot.
		if len(apps[i].Placements) == 0 {
			continue
		}
		if byID == nil {
			byID = make(map[work.ID]*ports.HierarchyRecord, len(apps)-i)
			ids = make([]pgtype.UUID, 0, len(apps)-i)
		}
		ids = append(ids, postgresID(apps[i].ID))
		byID[apps[i].ID] = &apps[i]
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.ReadDockerServiceObservations(ctx, sqlgen.ReadDockerServiceObservationsParams{
		OrgID: postgresID(ref.OrganizationID), ProjectID: postgresID(ref.ProjectID),
		EnvironmentID: postgresID(ref.EnvironmentID), ApplicationIds: ids,
	})
	if err != nil {
		return lookupError(err)
	}
	for _, row := range rows {
		sample := ports.ServiceObservation{Name: row.ServiceName, ObservedAt: row.ObservedAt.Time,
			ReadyReplicas: int(row.ReadyReplicas), Restarts: int(row.Restarts), OOMKilled: row.OomKilled}
		if row.ExitCode >= 0 {
			sample.LastExitCode = new(int(row.ExitCode))
		}
		app := byID[row.ApplicationID.Bytes]
		app.Services = append(app.Services, sample)
	}
	return nil
}

func retainedCandidates(state releases.State) ([]ports.RetainedInstance, time.Time) {
	var result []ports.RetainedInstance
	var at time.Time
	if state.Run != nil {
		for _, progress := range state.Run.Progress {
			if progress.ObservedAt.After(at) {
				at = progress.ObservedAt
			}
		}
	}
	for _, placement := range sortedIDs(maps.Keys(state.Placements)) {
		targets := state.Placements[placement].Targets
		for _, id := range sortedIDs(maps.Keys(targets)) {
			for _, kept := range targets[id].Retained {
				if !kept.Candidate {
					continue
				}
				item := ports.RetainedInstance{Revision: kept.ID, Operation: kept.Operation, HasOrdinal: kept.RestartOrdinal != nil}
				if item.HasOrdinal {
					item.Ordinal = *kept.RestartOrdinal
				}
				result = append(result, item)
			}
		}
	}
	return result, at
}

func sortedIDs(ids iter.Seq[work.ID]) []work.ID {
	return slices.SortedFunc(ids, func(a, b work.ID) int { return bytes.Compare(a[:], b[:]) })
}
