//go:build integration

package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BenchmarkBackendScaling always owns its database. The same file runs against
// the previous schema and generated queries without a second implementation.
func BenchmarkBackendScaling(b *testing.B) {
	ctx, dsn := testkit.Postgres(b)
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = admin.Close(context.WithoutCancel(ctx)) })
	exec := func(sql string) {
		b.Helper()
		if _, err := admin.Exec(ctx, sql); err != nil {
			b.Fatal(err)
		}
	}
	exec(testkit.PostgresInstallSQL(b, "../../../db", admin.Config().Database))
	exec("SET LOCAL ROLE codename_migrator;\n" + testkit.PostgresMigrationUp(b, "../../../db/schema", "init"))
	api, apiTrace := scalingStore(b, ctx, dsn, API)
	history := &IdentityStore{store: api, installation: scopeA.Ref().InstallationID}
	worker, workerTrace := scalingStore(b, ctx, dsn, Worker)
	for _, size := range []int{1000, 20000} {
		exec(fmt.Sprintf(scalingSeed, size))
		apiTrace.historyPages(b, ctx, admin, history, size)
		workerTrace.dispatchScans(b, ctx, exec, worker, size)
	}
}

func (apiTrace *scalingTrace) historyPages(b *testing.B, ctx context.Context, admin *pgx.Conn, history *IdentityStore, size int) {
	ref := scopeA.Ref()
	for _, kind := range []struct{ name, cursor string }{
		{"operations", "SELECT created_at,id FROM codename.operations ORDER BY created_at DESC,id DESC OFFSET $1 LIMIT 1"},
		{"audit", "SELECT occurred_at,public_id FROM codename.audit_events ORDER BY occurred_at DESC,public_id DESC OFFSET $1 LIMIT 1"},
	} {
		page := ports.HistoryQuery{Kind: kind.name, Scope: ref, Limit: 51}
		for _, offset := range []int{0, size * 9 / 10} {
			if offset > 0 {
				var id pgtype.UUID
				if err := admin.QueryRow(ctx, kind.cursor, offset-1).Scan(&page.Before, &id); err != nil {
					b.Fatal(err)
				}
				page.BeforeID = id.Bytes
				if kind.name == "operations" {
					page.BeforeOrg = ref.OrganizationID
				}
			}
			b.Run(fmt.Sprintf("%s/%d/offset-%d", kind.name, size, offset), func(b *testing.B) {
				// BEGIN, combined installation and organization binding, page, COMMIT.
				apiTrace.measure(b, 4, func() {
					rows, err := history.ReadHistory(ctx, page)
					if err != nil || len(rows) != int(page.Limit) || cap(rows) != len(rows) {
						b.Fatalf("%s page: %d/%d rows, %v", kind.name, len(rows), cap(rows), err)
					}
				})
			})
		}
	}
}

func (workerTrace *scalingTrace) dispatchScans(b *testing.B, ctx context.Context, exec func(string), worker *Store, size int) {
	for _, scan := range []struct {
		name             string
		setup            string
		queries, notices int
	}{
		{"idle", "", 4, 0},
		{"scheduled", "UPDATE codename.dispatch_organizations SET next_check_at=now() WHERE org_id='" + orgA + "'", 6, 0},
		{"ready", "UPDATE codename.outbox SET visible_at=now() WHERE dedup_key::int<=100", 6, 64},
	} {
		if scan.setup != "" {
			exec(scan.setup)
		}
		b.Run(fmt.Sprintf("dispatch/%d/%s", size, scan.name), func(b *testing.B) {
			workerTrace.measure(b, scan.queries, func() {
				// A microsecond makes the same scan due again by the next transaction.
				org, batch, err := worker.NextDispatchBatch(ctx, time.Microsecond)
				if err != nil || len(batch) != scan.notices || cap(batch) != len(batch) || (scan.name != "idle" && org != scopeA.Ref().OrganizationID) {
					b.Fatalf("dispatch: %s, %d/%d notices, %v", org, len(batch), cap(batch), err)
				}
			})
		})
	}
}

// One connection and one caller per role. Count transaction control and scope
// bindings too. Pool setup and the untimed warm-up are outside the sample.
type scalingTrace struct{ queries int }

func (t *scalingTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	t.queries++
	return ctx
}

func (*scalingTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (t *scalingTrace) measure(b *testing.B, queries int, run func()) {
	b.Helper()
	run()
	t.queries = 0
	b.ReportAllocs()
	for b.Loop() {
		run()
	}
	if t.queries != queries*b.N {
		b.Fatalf("%d SQL calls for %d requests, want %d per request", t.queries, b.N, queries)
	}
	b.ReportMetric(float64(t.queries)/float64(b.N), "SQL/op")
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "requests/s")
}

func scalingStore(b *testing.B, ctx context.Context, dsn string, role Role) (*Store, *scalingTrace) {
	b.Helper()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		b.Fatal(err)
	}
	trace := &scalingTrace{}
	cfg.ConnConfig.Tracer = trace
	cfg.MaxConns = 1
	cfg.ConnConfig.RuntimeParams = map[string]string{
		"role": string(role), "search_path": "pg_catalog,codename,pg_temp",
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	return &Store{pool: pool, role: role, installation: scopeA.Ref().InstallationID}, trace
}

// Only the disposable seed skips parent rows. Reads use the API and worker
// roles. Groups of 1,024 operations share a timestamp across 128 applications.
const scalingSeed = `
BEGIN;
SET LOCAL session_replication_role = replica;
TRUNCATE codename.operations, codename.audit_events, codename.dispatch_organizations, codename.outbox CASCADE;
INSERT INTO codename.operations(org_id,id,project_id,environment_id,plan_id,plan_digest,actor_id,
    subject_kind,subject_id,action,scope_kind,authority,authority_ref,trust_generation,policy_generation,created_at)
SELECT '` + orgA + `', md5(g::text)::uuid, md5((g %% 8)::text)::uuid, md5((g %% 32)::text)::uuid,
    md5(g::text)::uuid,sha256(int8send(g)),'` + subjectA + `','Application',md5((g %% 128)::text)::uuid,
    'planAppDeploy','environment','managed','` + subjectA + `',1,1,now() - make_interval(secs => (g-1)/1024)
FROM generate_series(1,%[1]d) g;
INSERT INTO codename.audit_events(org_id,public_id,request_id,action,result,safe_fields,occurred_at)
SELECT '` + orgA + `', md5(g::text)::uuid, md5(g::text)::uuid, 'fixture.audit', 'allowed', '{}',
    now() - make_interval(secs => (g-1)/1024)
FROM generate_series(1,%[1]d) g;
INSERT INTO codename.dispatch_organizations(org_id,installation_id,next_check_at)
SELECT CASE WHEN g=1 THEN '` + orgA + `'::uuid ELSE md5(g::text)::uuid END,
    '00000000-0000-4000-8000-000000000001',now() + interval '1 day'
FROM generate_series(1,%[1]d) g;
INSERT INTO codename.outbox(org_id,id,operation_id,event_kind,dedup_key,payload,trust_generation,visible_at)
SELECT '` + orgA + `',md5(g::text)::uuid,md5(g::text)::uuid,'operation.step',g::text,'{"step_no":0}',1,now() + interval '1 day'
FROM generate_series(1,%[1]d) g;
ANALYZE codename.operations,codename.audit_events,codename.dispatch_organizations,codename.outbox;
COMMIT;`
