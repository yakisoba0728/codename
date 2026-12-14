//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/worker/supply"
	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit"
	"github.com/jackc/pgx/v5"
)

type previewFixture struct {
	ctx          context.Context
	admin        *pgx.Conn
	store        *postgres.Store
	installation work.ID
	org, source  work.ID
	actor        ports.Principal
}

func newPreviewFixture(t *testing.T) (*previewFixture, map[string]string) {
	t.Helper()
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	migrations, err := filepath.Abs("../../../db/migrations")
	require(t, err)
	env := migrationEnv(t, dsns["migrator"], "codename_migrator")
	run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", env, "-dir", migrations, "-table", "codename_migrations.goose_db_version", "up")
	store, err := postgres.Open(ctx, dsns["api"], postgres.API, 3)
	require(t, err)
	t.Cleanup(store.Close)
	actor, err := model.NewSubject(model.SubjectID(newFixtureID(t)), model.SubjectSystem)
	require(t, err)
	f := &previewFixture{
		ctx: ctx, admin: admin, store: store, actor: actor,
		installation: newFixtureID(t), org: newFixtureID(t), source: newFixtureID(t),
	}
	f.seedSource(t)
	return f, dsns
}

func TestPreviewLookupPostgres(t *testing.T) {
	f, dsns := newPreviewFixture(t)

	t.Run("NoGroupIsInert", func(t *testing.T) {
		if fence := f.begin(t, 1); fence.Number != 0 {
			t.Fatalf("a source without a preview group got a fence: %+v", fence)
		}
		if got := f.scalar(t, "SELECT count(*) FROM codename.preview_pulls"); got != "0" {
			t.Fatalf("pull rows without a group = %s", got)
		}
	})
	group := f.seedGroup(t)
	t.Run("TransitionsQueueWork", func(t *testing.T) { f.checkTransitions(t, 7) })
	t.Run("StaleFenceHasNoEffect", func(t *testing.T) { f.checkStaleFence(t, 7) })
	t.Run("ForkRetiresActiveOnly", func(t *testing.T) { f.checkFork(t, 7, 8) })
	t.Run("CapacityRefusesNewPullRequests", func(t *testing.T) { f.checkCapacity(t, group, 7, 9) })
	t.Run("FailedReadClearsPending", func(t *testing.T) { f.checkFailedRead(t, 7) })
	t.Run("WorkerLookupQueuesOneDeploy", func(t *testing.T) { f.checkWorkerLookup(t, group, 21) })
	t.Run("TenantIsolation", func(t *testing.T) { f.checkIsolation(t, dsns["api"]) })
}

func (f *previewFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := f.admin.Exec(f.ctx, query, args...)
	require(t, err)
}

func (f *previewFixture) scalar(t *testing.T, query string, args ...any) string {
	t.Helper()
	var out string
	require(t, f.admin.QueryRow(f.ctx, "SELECT coalesce(("+query+")::text, '')", args...).Scan(&out))
	return out
}

func (f *previewFixture) seedSource(t *testing.T) {
	t.Helper()
	f.exec(t, "INSERT INTO codename.installations(id,access_profile,isolation_profile,management_origin) VALUES ($1,'local','standard','http://127.0.0.1:8080')", f.installation.String())
	f.exec(t, "INSERT INTO codename.organizations(id,installation_id,name) VALUES ($1,$2,'preview-lookup')", f.org.String(), f.installation.String())
	keys := [2]work.ID{newFixtureID(t), newFixtureID(t)}
	for i, version := range keys {
		ref := newFixtureID(t)
		f.exec(t, "INSERT INTO codename.secret_refs(org_id,id,secret_key,delivery_mode) VALUES ($1,$2,$3,'file')",
			f.org.String(), ref.String(), []string{"SOURCE_KEY", "WEBHOOK_KEY"}[i])
		f.exec(t, "INSERT INTO codename.secret_versions(org_id,secret_id,id,version_no,purpose) VALUES ($1,$2,$3,1,$4)",
			f.org.String(), ref.String(), version.String(), []string{"source-key", "webhook"}[i])
	}
	f.exec(t, `INSERT INTO codename.source_connections(org_id,id,name,github_app_id,github_installation_id,repository_id,
approved_branch,private_key_version_id,webhook_secret_version_id) VALUES ($1,$2,'preview','1','2','3','main',$3,$4)`,
		f.org.String(), f.source.String(), keys[0].String(), keys[1].String())
}

func (f *previewFixture) seedGroup(t *testing.T) work.ID {
	t.Helper()
	project, environment, application, placement, group, variables := newFixtureID(t), newFixtureID(t), newFixtureID(t), newFixtureID(t), newFixtureID(t), newFixtureID(t)
	f.exec(t, "INSERT INTO codename.projects(org_id,id,name) VALUES($1,$2,'preview-project')", f.org.String(), project.String())
	f.exec(t, "INSERT INTO codename.environments(org_id,project_id,id,name) VALUES($1,$2,$3,'preview-environment')", f.org.String(), project.String(), environment.String())
	f.exec(t, "INSERT INTO codename.applications(org_id,project_id,environment_id,id,name,spec_digest,spec) VALUES($1,$2,$3,$4,'preview-app',sha256('{}'::bytea),'{}')",
		f.org.String(), project.String(), environment.String(), application.String())
	f.exec(t, "INSERT INTO codename.placement_groups(org_id,id,name,runtime) VALUES($1,$2,'preview-docker','docker')", f.org.String(), placement.String())
	f.exec(t, "INSERT INTO codename.environments(org_id,project_id,id,name) VALUES($1,$2,$3,'preview-variables')", f.org.String(), project.String(), variables.String())
	f.exec(t, "INSERT INTO codename.preview_groups(org_id,id,source_id,application_id,placement_group_id,project_id,variables_environment_id) VALUES($1,$2,$3,$4,$5,$6,$7)",
		f.org.String(), group.String(), f.source.String(), application.String(), placement.String(), project.String(), variables.String())
	return group
}

func (f *previewFixture) begin(t *testing.T, number int) ports.GitHubLookupFence {
	t.Helper()
	fence, err := f.store.BeginPullRequestLookup(f.ctx, f.installation, f.actor,
		ports.PullRequestLookupKey{Organization: f.org, Source: ports.SourceConnectionRef(f.source), Number: number})
	require(t, err)
	return fence
}

func (f *previewFixture) record(t *testing.T, fence ports.GitHubLookupFence, observation ports.PullRequestObservation) ports.GitHubLookupResult {
	t.Helper()
	observation.Organization, observation.Delivery = f.org, newFixtureID(t)
	observation.Source, observation.Fence, observation.At = ports.SourceConnectionRef(f.source), fence.Number, time.Now()
	result, err := f.store.RecordPullRequestObservation(f.ctx, f.installation, f.actor, observation)
	require(t, err)
	return result
}

func sameRepository(number int, head string) ports.PullRequestObservation {
	return ports.PullRequestObservation{
		Number: number, Open: true, BaseRepositoryID: 3, HeadRepositoryID: 3, BaseBranch: "main", Head: strings.Repeat(head, 40),
	}
}

func (f *previewFixture) observe(t *testing.T, observation ports.PullRequestObservation) ports.GitHubLookupResult {
	t.Helper()
	return f.record(t, f.begin(t, observation.Number), observation)
}

func (f *previewFixture) expectState(t *testing.T, number int, want string) {
	t.Helper()
	got := f.scalar(t, "SELECT phase || ':' || candidate_generation || ':' || coalesce(left(head_sha, 1), '-') || ':' || coalesce(reason, '-') FROM codename.preview_pulls WHERE number = $1", number)
	if got != want {
		t.Fatalf("pull request %d state = %s, want %s", number, got, want)
	}
}

func (f *previewFixture) expectWork(t *testing.T, want string) {
	t.Helper()
	got := f.scalar(t, `SELECT string_agg(number || ':' || effect || ':' || candidate_generation, ',' ORDER BY created_at, id)
FROM codename.preview_work`)
	if got != want {
		t.Fatalf("queued work = %s, want %s", got, want)
	}
}

func (f *previewFixture) checkTransitions(t *testing.T, number int) {
	t.Helper()
	if result := f.observe(t, sameRepository(number, "a")); !result.Accepted || !result.Admitted {
		t.Fatalf("opening did not queue a deploy: %+v", result)
	}
	f.expectState(t, number, "active:1:a:-")
	if result := f.observe(t, sameRepository(number, "a")); !result.Accepted || result.Admitted {
		t.Fatalf("the same head queued work again: %+v", result)
	}
	f.expectWork(t, "7:deploy:1")
	if !f.observe(t, sameRepository(number, "b")).Admitted {
		t.Fatal("a new head did not queue a deploy")
	}
	f.expectState(t, number, "active:2:b:-")
	closed := sameRepository(number, "b")
	closed.Open = false
	if !f.observe(t, closed).Admitted {
		t.Fatal("closing did not queue a retire")
	}
	f.expectState(t, number, "retired:2:b:closed")
	if result := f.observe(t, closed); !result.Accepted || result.Admitted {
		t.Fatalf("closing twice queued work again: %+v", result)
	}
	if !f.observe(t, sameRepository(number, "b")).Admitted {
		t.Fatal("reopening the same head did not queue a new candidate")
	}
	f.expectState(t, number, "active:3:b:-")
	f.expectWork(t, "7:deploy:1,7:deploy:2,7:retire:2,7:deploy:3")
	if got := f.scalar(t, "SELECT expires_at > clock_timestamp() + interval '71 hours' FROM codename.preview_pulls WHERE number = 7"); got != "true" {
		t.Fatal("the candidate did not get the default 72 hour lifetime")
	}
}

func (f *previewFixture) checkStaleFence(t *testing.T, number int) {
	t.Helper()
	older := f.begin(t, number)
	if busy := f.begin(t, number); busy.Number != 0 {
		t.Fatal("a concurrent signal opened a second live lookup")
	}
	f.exec(t, "UPDATE codename.preview_pulls SET lookup_expires_at = clock_timestamp() - interval '1 second' WHERE number = $1", number)
	newer := f.begin(t, number)
	if newer.Number != older.Number+1 {
		t.Fatalf("takeover fence = %d, want %d", newer.Number, older.Number+1)
	}
	if !f.record(t, newer, sameRepository(number, "c")).Admitted {
		t.Fatal("the newer read was not applied")
	}
	if late := f.record(t, older, sameRepository(number, "d")); late.Accepted || late.Admitted {
		t.Fatalf("the older read had an effect: %+v", late)
	}
	f.expectState(t, number, "active:4:c:-")
	pending := f.begin(t, number)
	f.begin(t, number)
	if result := f.record(t, pending, sameRepository(number, "c")); !result.Accepted || result.Next.Number != pending.Number+1 {
		t.Fatalf("a pending signal did not get exactly one more lookup: %+v", result)
	}
	f.exec(t, "UPDATE codename.preview_pulls SET lookup_expires_at = NULL, lookup_pending = false WHERE number = $1", number)
}

func (f *previewFixture) checkFork(t *testing.T, active, absent int) {
	t.Helper()
	fork := sameRepository(active, "c")
	fork.HeadRepositoryID = 99
	if !f.observe(t, fork).Admitted {
		t.Fatal("a fork head did not retire the active preview")
	}
	f.expectState(t, active, "retired:4:c:fork")
	fork = sameRepository(absent, "e")
	fork.HeadRepositoryID = 0
	before := f.scalar(t, "SELECT count(*) FROM codename.preview_work")
	if result := f.observe(t, fork); !result.Accepted || result.Admitted {
		t.Fatalf("a fork with no preview queued work: %+v", result)
	}
	f.expectState(t, absent, "absent:0:-:-")
	if after := f.scalar(t, "SELECT count(*) FROM codename.preview_work"); after != before {
		t.Fatalf("work rows %s → %s", before, after)
	}
}

func (f *previewFixture) checkCapacity(t *testing.T, group work.ID, active, refused int) {
	t.Helper()
	f.exec(t, "UPDATE codename.preview_groups SET max_active = 1 WHERE id = $1", group.String())
	if !f.observe(t, sameRepository(active, "f")).Admitted {
		t.Fatal("the first preview was refused")
	}
	f.expectState(t, active, "active:5:f:-")
	if result := f.observe(t, sameRepository(refused, "1")); !result.Accepted || result.Admitted {
		t.Fatalf("the second preview was admitted over the limit: %+v", result)
	}
	f.expectState(t, refused, "absent:0:-:-")
	if got := f.scalar(t, "SELECT observed_fence_no FROM codename.preview_pulls WHERE number = $1", refused); got != "0" {
		t.Fatalf("a refused candidate recorded its fence %s", got)
	}
	if !f.observe(t, sameRepository(active, "2")).Admitted {
		t.Fatal("an update of the active preview was refused by the limit")
	}
	f.expectState(t, active, "active:6:2:-")
}

func (f *previewFixture) checkFailedRead(t *testing.T, number int) {
	t.Helper()
	fence := f.begin(t, number)
	result := f.record(t, fence, ports.PullRequestObservation{Number: number, Failed: true})
	if !result.Accepted || result.Admitted || result.Next.Number != 0 {
		t.Fatalf("a failed read result = %+v", result)
	}
	f.expectState(t, number, "active:6:2:-")
	if next := f.begin(t, number); next.Number != fence.Number+1 {
		t.Fatalf("pending was not cleared: next fence %d after %d", next.Number, fence.Number)
	}
}

// pullRequestIntake is the API side of the lookup IPC, called in process.
type pullRequestIntake struct{ f *previewFixture }

func (i pullRequestIntake) BeginPullRequest(ctx context.Context, key ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
	return i.f.store.BeginPullRequestLookup(ctx, i.f.installation, i.f.actor, key)
}

func (i pullRequestIntake) RecordPullRequest(ctx context.Context, observation ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
	return i.f.store.RecordPullRequestObservation(ctx, i.f.installation, i.f.actor, observation)
}

func (f *previewFixture) checkWorkerLookup(t *testing.T, group work.ID, number int) {
	t.Helper()
	f.exec(t, "UPDATE codename.preview_groups SET max_active = 10 WHERE id = $1", group.String())
	before := f.scalar(t, "SELECT count(*) FROM codename.preview_work WHERE effect = 'deploy'")
	head := strings.Repeat("c", 40)
	lookup := supply.PullRequestLookup{
		Intake: pullRequestIntake{f},
		Read: func(context.Context, supply.GitHubBranch, int) (supply.PullRequest, error) {
			return supply.PullRequest{Open: true, BaseRepositoryID: 3, HeadRepositoryID: 3, BaseBranch: "main", Head: head}, nil
		},
	}
	hook := domain.GitHubHook{Source: ports.SourceConnectionRef(f.source), RepositoryID: 3, InstallationID: 2, Ref: "refs/heads/main"}
	require(t, lookup.Observe(f.ctx, f.org, hook, domain.PullRequestSignal{Number: number}))
	if after := f.scalar(t, "SELECT count(*) FROM codename.preview_work WHERE effect = 'deploy'"); after != fmt.Sprint(mustInt(t, before)+1) {
		t.Fatalf("deploy rows %s -> %s, want exactly one more", before, after)
	}
	f.expectState(t, number, "active:1:c:-")
	if got := f.scalar(t, "SELECT count(*) FROM codename.preview_work WHERE number = $1 AND head_sha = $2", number, head); got != "1" {
		t.Fatalf("work rows for pull request %d = %s", number, got)
	}
}

func mustInt(t *testing.T, value string) int {
	t.Helper()
	n, err := strconv.Atoi(value)
	require(t, err)
	return n
}

func (f *previewFixture) checkIsolation(t *testing.T, dsn string) {
	t.Helper()
	conn := connect(t, f.ctx, dsn)
	other := newFixtureID(t)
	for owner, want := range map[work.ID]string{f.org: "true", other: "false"} {
		tx, err := conn.Begin(f.ctx)
		require(t, err)
		_, err = tx.Exec(f.ctx, "SET LOCAL ROLE codename_api")
		require(t, err)
		_, err = tx.Exec(f.ctx, "SELECT set_config('app.org_id', $1, true)", owner.String())
		require(t, err)
		var visible bool
		require(t, tx.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM codename.preview_groups) > 0
AND (SELECT count(*) FROM codename.preview_pulls) > 0 AND (SELECT count(*) FROM codename.preview_work) > 0`).Scan(&visible))
		require(t, tx.Rollback(f.ctx))
		if fmt.Sprint(visible) != want {
			t.Fatalf("organization %s sees preview rows = %t", owner, visible)
		}
	}
}
