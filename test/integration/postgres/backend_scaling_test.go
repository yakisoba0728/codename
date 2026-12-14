//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/queue"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

const (
	// A few extra index rows may be read at the seam between the two cursor ranges.
	auditSeekSlack = 4
	scalingPeer    = "00000000-0000-4000-8000-00000000000b"
	scalingTime    = "2026-01-02T03:04:05Z"
)

var auditPagingBase = time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)

func scalingID(n int) string {
	return fmt.Sprintf("10000000-0000-4000-8000-%012x", n)
}

// The cursor lies inside a tie spanning thousands of rows. The previous
// timestamp is the closest distinct timestamp PostgreSQL can represent.
func TestBackendScaling(t *testing.T) {
	ctx, admin, dsns := migratedPostgres(t)
	root, err := filepath.Abs("../../..")
	require(t, err)
	h := newIndexHarness(t, ctx, admin, admin.Config().ConnString(), root, dsns["migrator"])
	h.checkOperationHistoryMigration(t)
	h.checkAuditHistoryMigration(t)
	t.Run("AuditPaging", func(t *testing.T) { h.checkAuditPaging(t, dsns["api"]) })
	execute(t, ctx, admin, scalingData+scalingAuditData)
	const args = "51,'" + indexOrg + "',NULL,NULL,NULL,'','{}',NULL,NULL,NULL,"
	h.checkIndexPlan(t, root, "ReadOperationHistory", "codename_api", "operations_org_history", args+"NULL,NULL,NULL", 51)
	cursor := fmt.Sprintf("'%s','%s','%s'", scalingTime, scalingID(1120), indexOrg)
	h.checkIndexPlan(t, root, "ReadOperationHistory", "codename_api", "operations_org_history", args+cursor, 51)
	t.Run("Cursor", func(t *testing.T) { h.checkOperationCursor(t, dsns["api"]) })
	h.checkAuditCursor(t, root)
	t.Run("Dispatch", func(t *testing.T) { h.checkDispatchScans(t, dsns["worker"]) })
}

func (h *indexHarness) checkOperationHistoryMigration(t *testing.T) {
	t.Helper()
	h.checkHistoryIndexMigration(t, "_operation_history_index.sql", "operations", "operations_org_history",
		"CREATE INDEX operations_org_history ON codename.operations USING btree (org_id, created_at DESC, id DESC)")
}

func (h *indexHarness) checkAuditHistoryMigration(t *testing.T) {
	t.Helper()
	h.checkHistoryIndexMigration(t, "_audit_history_index.sql", "audit_events", "audit_events_public_history",
		"CREATE INDEX audit_events_public_history ON codename.audit_events USING btree (org_id, occurred_at DESC, public_id DESC)")
}

func (h *indexHarness) checkHistoryIndexMigration(t *testing.T, suffix, table, index, definition string) {
	t.Helper()
	step := indexStep{suffix: suffix, version: migrationVersion(t, h.root, suffix), table: table,
		creates: map[string]string{index: definition}}
	h.requireCatalog(t, step, true)
	require(t, h.goose("30s", "down-to", strconv.FormatInt(step.version-1, 10)))
	h.requireCatalog(t, step, false)
	h.checkSkippedInvalid(t, step)
	h.checkOverlappingRuns(t, step)
	h.requireCatalog(t, step, true)
	require(t, h.goose("30s", "up"))
}

func (h *indexHarness) historyReader(t *testing.T, dsn string) (*postgres.IdentityStore, model.ScopeRef) {
	t.Helper()
	api, err := postgres.Open(h.ctx, dsn, postgres.API, 2)
	require(t, err)
	t.Cleanup(api.Close)
	ref := model.ScopeRef{InstallationID: mustID(t, indexInstallation), OrganizationID: mustID(t, indexOrg)}
	key := secretvalue.New(make([]byte, 32))
	t.Cleanup(key.Destroy)
	reader, err := postgres.NewIdentityStore(api, ref.InstallationID, key)
	require(t, err)
	return reader, ref
}

func (h *indexHarness) checkOperationCursor(t *testing.T, dsn string) {
	reader, ref := h.historyReader(t, dsn)
	at, err := time.Parse(time.RFC3339, scalingTime)
	require(t, err)
	query := ports.HistoryQuery{Kind: "operations", Scope: ref, Limit: 3, Before: at,
		BeforeID: mustID(t, scalingID(1026)), BeforeOrg: ref.OrganizationID}
	check := func(expected ...int) []ports.HistoryRecord {
		t.Helper()
		rows, err := reader.ReadHistory(h.ctx, query)
		require(t, err)
		if len(rows) != len(expected) {
			t.Fatalf("got %d records, want %v", len(rows), expected)
		}
		for i, n := range expected {
			if rows[i].ID.String() != scalingID(n) {
				t.Fatalf("record %d = %s, want %s", i, rows[i].ID, scalingID(n))
			}
		}
		return rows
	}
	rows := check(1025, 1024, 1023)
	if rows[0].Operation.Operation.Status.Detail != "review" || rows[1].Operation.FailureCode != "failed" {
		t.Fatal("lost operation details at the timestamp boundary")
	}
	query.BeforeOrg = mustID(t, scalingPeer)
	check(1026, 1025, 1024)
	query.Before, query.BeforeID, query.BeforeOrg = time.Time{}, work.ID{}, work.ID{}
	query.From, query.Until = at.Add(-time.Microsecond), at
	check(1024, 1023, 1022)
	query.Until = time.Time{}
	query.Phases = []string{"Held", "Failed"}
	check(1025, 1024)
	query.From = at
	check(1025)
}

// Audit rows share timestamps in groups of 3,072, so a deep cursor lies inside
// a tie. The seek must start at the cursor instead of walking newer rows.
func (h *indexHarness) checkAuditCursor(t *testing.T, root string) {
	t.Helper()
	const index = "audit_events_public_history"
	args := func(cursor string) string { return "'" + indexOrg + "','',NULL,NULL,51," + cursor }
	for _, tc := range []struct{ name, cursor string }{
		{"first page", "NULL,NULL"},
		{"deep page", "'" + scalingTime + "','" + scalingID(1120) + "'"},
		{"older group", "'" + scalingTime + "','" + scalingID(1025) + "'"},
	} {
		plan, elapsed := h.explain(t, generatedQuery(t, root, "ReadAuditHistory"), "codename_api", args(tc.cursor))
		read, used := rowsRead(plan, index)
		if plan.Rows != 51 || !used || read < 51 || read > 51+auditSeekSlack {
			t.Fatalf("audit %s: index %s ran %t, %g output rows, %.0f rows read; want 51 output rows and at most %d rows read (plan %+v)",
				tc.name, index, used, plan.Rows, read, 51+auditSeekSlack, plan)
		}
		t.Logf("audit %s: %s, %.0f rows read for 51, %.3f ms", tc.name, index, read, elapsed)
	}
}

// Pages of seven must concatenate to one full read, including pages that
// start and end inside a tie and every combination of the filters.
func (h *indexHarness) checkAuditPaging(t *testing.T, dsn string) {
	t.Helper()
	reader, ref := h.historyReader(t, dsn)
	execute(t, h.ctx, h.admin, `
		BEGIN;
		SET LOCAL session_replication_role = replica;
		INSERT INTO codename.audit_events (org_id,public_id,request_id,action,result,safe_fields,occurred_at)
		SELECT '`+indexOrg+`',md5('paging'||g)::uuid,gen_random_uuid(),
		    CASE WHEN g%3=0 THEN 'fixture.page' ELSE 'fixture.other' END,'allowed','{}',
		    '`+auditPagingBase.Format(time.RFC3339)+`'::timestamptz + make_interval(secs => g/10)
		FROM generate_series(1,120) g;
		COMMIT;`)
	for _, tc := range []struct {
		name        string
		action      string
		from, until time.Time
	}{
		{"all", "", time.Time{}, time.Time{}},
		{"window", "", auditPagingBase.Add(3 * time.Second), auditPagingBase.Add(9 * time.Second)},
		{"action", "fixture.page", time.Time{}, time.Time{}},
		{"action and window", "fixture.page", auditPagingBase.Add(3 * time.Second), auditPagingBase.Add(9 * time.Second)},
	} {
		rows, err := h.admin.Query(h.ctx, `SELECT public_id::text FROM codename.audit_events
			WHERE org_id=$1 AND ($2='' OR action=$2) AND ($3::timestamptz IS NULL OR occurred_at>=$3)
			AND ($4::timestamptz IS NULL OR occurred_at<$4) ORDER BY occurred_at DESC, public_id DESC`,
			indexOrg, tc.action, nullTime(tc.from), nullTime(tc.until))
		require(t, err)
		want, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require(t, err)
		if len(want) == 0 {
			t.Fatalf("%s: the fixture read nothing", tc.name)
		}
		query := ports.HistoryQuery{Kind: "audit", Scope: ref, Filter: tc.action, From: tc.from, Until: tc.until, Limit: 7}
		var got []string
		for {
			page, err := reader.ReadHistory(h.ctx, query)
			require(t, err)
			for _, record := range page {
				got = append(got, record.ID.String())
			}
			if len(page) < int(query.Limit) {
				break
			}
			last := page[len(page)-1]
			query.Before, query.BeforeID = last.At, last.ID
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: pages hold %d records, want %d in one read:\n%v\n%v", tc.name, len(got), len(want), got, want)
		}
	}
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (h *indexHarness) checkDispatchScans(t *testing.T, dsn string) {
	installation := mustID(t, indexInstallation)
	migrateFixtureQueue(t, h.ctx, h.admin, installation)
	store, err := postgres.OpenWorker(h.ctx, dsn, installation, 2, time.Minute)
	require(t, err)
	t.Cleanup(store.Close)
	worker, err := queue.NewRiver(store.QueuePool(), store.DispatchBinder, queue.RiverConfig{})
	require(t, err)
	scan := func(org work.ID, count int) []ports.DispatchRef {
		t.Helper()
		ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
		defer cancel()
		got, batch, err := store.NextDispatchBatch(ctx, time.Minute)
		require(t, err)
		if got != org || len(batch) != count {
			t.Fatalf("got org %s, %d notices, want %s, %d notices", got, len(batch), org, count)
		}
		return batch
	}
	// A busy organization must not block the second scanner. No scheduled
	// notice can be taken early, and a rollback must leave the first org due.
	tx, err := h.admin.Begin(h.ctx)
	require(t, err)
	defer func() { _ = tx.Rollback(h.ctx) }()
	_, err = tx.Exec(h.ctx, "SELECT FROM codename.dispatch_organizations WHERE org_id=$1 FOR UPDATE", indexOrg)
	require(t, err)
	scan(mustID(t, scalingPeer), 0)
	require(t, tx.Rollback(h.ctx))
	batch := scan(mustID(t, indexOrg), 64)
	for i, ref := range batch {
		if ref.OutboxID.String() != scalingID(i+1) || ref.OrganizationID.String() != indexOrg {
			t.Fatalf("notice %d returned out of order: %+v", i, ref)
		}
	}
	scan(work.ID{}, 0)
	h.checkPublication(t, worker, store, batch[0])
	h.checkFutureDispatchPlans(t)
}

func (h *indexHarness) checkPublication(t *testing.T, worker *queue.River, store *postgres.Store, ref ports.DispatchRef) {
	t.Helper()
	check := func(want int) {
		t.Helper()
		var jobs, published int
		require(t, h.admin.QueryRow(h.ctx, `SELECT
			(SELECT count(*) FROM codename_queue.river_job WHERE args->>'outbox_id'=$1),
			(SELECT count(*) FROM codename.outbox WHERE org_id=$2 AND published_at IS NOT NULL)`,
			ref.OutboxID.String(), indexOrg).Scan(&jobs, &published))
		if jobs != want || published != want {
			t.Fatalf("got %d jobs and %d publications, want %d of each", jobs, published, want)
		}
	}
	abort := errors.New("abort after River insertion")
	binder := store.DispatchBinder(func(ctx context.Context, tx pgx.Tx, notice ports.DispatchNotice) error {
		if err := worker.Enqueue(ctx, tx, notice); err != nil {
			return err
		}
		return abort
	})
	if err := queue.Publish(h.ctx, binder, ref); !errors.Is(err, abort) {
		t.Fatalf("expected publication to abort, got %v", err)
	}
	check(0)
	for range 2 {
		require(t, worker.Dispatch(h.ctx, ref))
		check(1)
	}
}

// At idle, neither lookup should fetch and discard future rows. Run each
// statement as the worker with the same installation and organization bindings.
func (h *indexHarness) checkFutureDispatchPlans(t *testing.T) {
	t.Helper()
	execute(t, h.ctx, h.admin, `
		UPDATE codename.outbox SET visible_at = now() + interval '1 day' WHERE org_id = '`+indexOrg+`';
		ANALYZE codename.dispatch_organizations, codename.outbox;`)
	for _, query := range []struct{ name, args, index string }{
		{"TakeDispatchOrg", "0.25", "dispatch_due"},
		{"PendingStepNotices", "'" + indexOrg + "'", "outbox_pending"},
	} {
		plan, elapsed := h.explain(t, generatedQuery(t, h.root, query.name), "codename_worker", query.args)
		read, used := rowsRead(plan, query.index)
		if !used || read != 0 || plan.Rows != 0 {
			t.Fatalf("%s should skip all future rows using %s: %+v", query.name, query.index, plan)
		}
		t.Logf("%s: %s, no future rows read, %.3f ms", query.name, query.index, elapsed)
	}
}

// Four thousand audit rows tie like the operations above: 1,024 a microsecond
// earlier, the rest at scalingTime.
const scalingAuditData = `
BEGIN;
SET LOCAL session_replication_role = replica;
INSERT INTO codename.audit_events (org_id,public_id,request_id,action,result,safe_fields,occurred_at)
SELECT '` + indexOrg + `',('10000000-0000-4000-8000-' || lpad(to_hex(g),12,'0'))::uuid,gen_random_uuid(),'fixture.audit','allowed','{}',
    '` + scalingTime + `'::timestamptz - CASE WHEN g<=1024 THEN interval '1 microsecond' ELSE interval '0' END
FROM generate_series(1,4096) g;
ANALYZE codename.audit_events;
COMMIT;`

const scalingData = `
BEGIN;
SET LOCAL session_replication_role = replica;
INSERT INTO codename.operations (org_id,id,project_id,environment_id,plan_id,plan_digest,actor_id,subject_kind,subject_id,
    action,scope_kind,authority,authority_ref,trust_generation,policy_generation,created_at,phase,reason,finished_at)
SELECT '` + indexOrg + `',('10000000-0000-4000-8000-' || lpad(to_hex(g),12,'0'))::uuid,
    '` + indexProject + `','` + indexEnvironment + `',gen_random_uuid(),sha256(int8send(g)),'` + indexActor + `',
    'Application','` + indexApplication + `','planAppDeploy','environment','managed','` + indexActor + `',1,1,
    '` + scalingTime + `'::timestamptz - CASE WHEN g<=1024 THEN interval '1 microsecond' ELSE interval '0' END,
    (CASE g WHEN 1025 THEN 'Held' WHEN 1024 THEN 'Failed' ELSE 'Queued' END)::codename.operation_phase,
    CASE WHEN g=1025 THEN 'risk-escalated' END, CASE WHEN g=1024 THEN now() END
FROM generate_series(1,4096) g;
INSERT INTO codename.audit_events (org_id,public_id,operation_id,request_id,action,result,safe_fields)
SELECT org_id,gen_random_uuid(),id,gen_random_uuid(),'operation.risk-escalated','allowed','{"detail":"review"}'
FROM codename.operations WHERE phase='Held';
INSERT INTO codename.domain_events(org_id,id,event_type,source,occurred_at,payload)
SELECT org_id,gen_random_uuid(),'example.codename.operation.failed','/api/v1/operations/'||id::text,now(),'{"data":{"reason":"failed"}}'
FROM codename.operations WHERE phase='Failed';
INSERT INTO codename.dispatch_organizations(org_id,installation_id,next_check_at)
VALUES ('` + indexOrg + `','` + indexInstallation + `',now()), ('` + scalingPeer + `','` + indexInstallation + `',now());
INSERT INTO codename.dispatch_organizations(org_id,installation_id,next_check_at)
SELECT id,'` + indexInstallation + `',now()+interval '1 day' FROM codename.operations;
INSERT INTO codename.outbox(org_id,id,operation_id,event_kind,dedup_key,payload,trust_generation,visible_at)
SELECT org_id,id,id,'operation.step',id::text,'{"step_no":0}',1,now() FROM codename.operations;
INSERT INTO codename.outbox(org_id,id,operation_id,event_kind,dedup_key,payload,trust_generation,visible_at)
SELECT '` + scalingPeer + `',id,id,'operation.step',id::text,'{"step_no":0}',1,now()+interval '1 day' FROM codename.operations;
ANALYZE codename.operations,codename.outbox,codename.dispatch_organizations;
COMMIT;`
