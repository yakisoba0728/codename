package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestReleasePageSharesPlacementStateButKeepsTargetsSeparate(t *testing.T) {
	ctx, api := openFixture(t, API)
	admin := fixtureAdmin(t, ctx)
	ref := scopeA.Ref()
	ref.ProjectID, ref.EnvironmentID = workID(projectA), workID(environmentA)
	scope, err := model.NewTenantScope(scopeA.Subject(), work.ScopeEnvironment, ref)
	requireOK(t, err)
	org, project, env, app := postgresID(ref.OrganizationID), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), mustID(applicationA)
	id := func(n byte) pgtype.UUID { return postgresID(work.ID{0: 0xe5, 6: 0x40, 8: 0x80, 15: n}) }
	older, newer, current, previous := id(1), id(2), id(3), id(4)
	shared, extra, server := id(5), id(6), id(7)
	at := time.Date(2001, 1, 2, 3, 4, 5, 0, time.UTC)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		adminExec(t, cleanup, admin, "DELETE FROM codename.release_target_states WHERE org_id=$1 AND release_id IN ($2,$3)", org, older, newer)
		adminExec(t, cleanup, admin, "DELETE FROM codename.release_placement_states WHERE org_id=$1 AND placement_id=$2", org, shared)
		adminExec(t, cleanup, admin, "DELETE FROM codename.release_placements WHERE org_id=$1 AND release_id IN ($2,$3)", org, older, newer)
		adminExec(t, cleanup, admin, "DELETE FROM codename.releases WHERE org_id=$1 AND id IN ($2,$3)", org, older, newer)
	})
	adminExec(t, ctx, admin, `INSERT INTO codename.releases
		(org_id,project_id,environment_id,application_id,id,revision_id,phase,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,'Ready',$9),($1,$2,$3,$4,$7,$8,'Ready',$9)`,
		org, project, env, app, older, previous, newer, current, at)
	adminExec(t, ctx, admin, `INSERT INTO codename.release_placements
		(org_id,project_id,environment_id,application_id,release_id,placement_id)
		VALUES ($1,$2,$3,$4,$5,$7),($1,$2,$3,$4,$6,$8),($1,$2,$3,$4,$6,$7)`,
		org, project, env, app, older, newer, shared, extra)
	adminExec(t, ctx, admin, `INSERT INTO codename.release_placement_states
		(org_id,project_id,environment_id,application_id,placement_id,active_revision_id,last_healthy_revision_id)
		VALUES ($1,$2,$3,$4,$5,$6,$6)`, org, project, env, app, shared, current)
	adminExec(t, ctx, admin, `INSERT INTO codename.release_target_states
		(org_id,project_id,environment_id,application_id,release_id,placement_id,target_id,serving_revision_id,phase,observed_generation,observed_at)
		VALUES ($1,$2,$3,$4,$5,$7,$8,$9,'Ready',1,$10),($1,$2,$3,$4,$6,$7,$8,NULL,'Pending',0,$10)`,
		org, project, env, app, older, newer, shared, server, previous, at)

	query := ports.ReleaseQuery{Scope: scope, Application: app.Bytes, Limit: 2, AsOf: at}
	page, err := api.Releases(ctx, query)
	requireOK(t, err)
	want := ports.ReleasePlacementRecord{ID: shared.Bytes, Active: current.Bytes, LastHealthy: current.Bytes, Rollback: previous.Bytes}
	if len(page) != 2 || page[0].ID != newer.Bytes || page[1].ID != older.Bytes ||
		!slices.Equal(page[0].Placements, []ports.ReleasePlacementRecord{want, {ID: extra.Bytes}}) ||
		!slices.Equal(page[1].Placements, []ports.ReleasePlacementRecord{want}) ||
		!slices.Equal(page[0].Targets, []ports.ReleaseTargetRecord{{ID: server.Bytes, Phase: "Pending", ObservedAt: at}}) ||
		!slices.Equal(page[1].Targets, []ports.ReleaseTargetRecord{{ID: server.Bytes, Revision: previous.Bytes, Phase: "Ready", ObservedAt: at}}) {
		t.Fatalf("unexpected release page: %+v", page)
	}
	query.Before, query.BeforeTime = page[0].CursorPosition()
	next, err := api.Releases(ctx, query)
	requireOK(t, err)
	if len(next) != 1 || next[0].ID != page[1].ID || !slices.Equal(next[0].Placements, page[1].Placements) ||
		!slices.Equal(next[0].Targets, page[1].Targets) {
		t.Fatalf("unexpected progress after cursor: %+v", next)
	}
}
