//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/queue"
	"github.com/codename-dev/codename/internal/cp/bootstrap"
	"github.com/codename-dev/codename/internal/domain/observability"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const notificationURL = "https://receiver.example.test/events"

// Never resolve or dial the configured endpoint. Only the test TLS listener is reachable.
type localNotifications struct {
	server *httptest.Server
	status atomic.Int32
	bodies chan []byte
}

func newLocalNotifications(t *testing.T) *localNotifications {
	t.Helper()
	n := &localNotifications{bodies: make(chan []byte, 32)}
	n.status.Store(204)
	n.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/cloudevents+json" || r.Header.Get("Authorization") != "" {
			t.Error("invalid notification request")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		n.bodies <- body
		w.WriteHeader(int(n.status.Load()))
	}))
	t.Cleanup(n.server.Close)
	return n
}

func (n *localNotifications) Do(ctx context.Context, dest ports.ApprovedDestination, in ports.BoundedRequest) (ports.BoundedResponse, error) {
	if _, err := dest.ResolveURL(in.URL); err != nil || in.URL != notificationURL || in.FollowRedirects {
		return ports.BoundedResponse{}, ports.ErrDestination
	}
	req, err := http.NewRequestWithContext(ctx, in.Method, n.server.URL, bytes.NewReader(in.Body))
	if err != nil {
		return ports.BoundedResponse{}, err
	}
	req.Header = http.Header(in.Header).Clone()
	resp, err := n.server.Client().Do(req)
	if err != nil {
		return ports.BoundedResponse{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return ports.BoundedResponse{Status: resp.StatusCode}, nil
}

func (n *localNotifications) receive(t *testing.T, op work.ID, kind string) []byte {
	t.Helper()
	select {
	case body := <-n.bodies:
		var event observability.CloudEvent
		require(t, json.Unmarshal(body, &event))
		if event.SpecVersion != "1.0" || event.ID == (work.ID{}) || event.Time.IsZero() || string(event.Type) != kind ||
			event.Source != "/api/v1/operations/"+op.String() || event.Data.OperationRef != op ||
			event.Data.SubjectRef != (observability.EventSubject{Kind: "Operation", UID: op}) {
			t.Fatalf("unexpected event %s", body)
		}
		encoded, err := json.Marshal(event)
		require(t, err)
		if !bytes.Equal(body, encoded) {
			t.Fatal("unexpected outbound fields")
		}
		return body
	case <-time.After(10 * time.Second):
		t.Fatal("no local notification")
		return nil
	}
}

type operationNoticeLab struct {
	admin      *pgx.Conn
	org        work.ID
	worker     *postgres.Store
	receiver   *localNotifications
	handler    bootstrap.OperationNotifications
	dispatcher *queue.River
}

func newOperationNoticeLab(t *testing.T) (context.Context, operationNoticeLab) {
	t.Helper()
	ctx, admin, dsns := migratedPostgres(t)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	var org, installation stringID
	require(t, admin.QueryRow(ctx, "SELECT org_id::text,installation_id::text FROM codename.installation_owners").Scan(&org, &installation))
	provisionBackupRiver(t, ctx, dsns["migrator"], work.ID(installation))
	worker, err := postgres.OpenWorker(ctx, dsns["worker"], work.ID(installation), 8, postgres.DefaultLeaseTTL)
	require(t, err)
	t.Cleanup(worker.Close)
	receiver := newLocalNotifications(t)
	handler := bootstrap.OperationNotifications{Store: worker, Installation: work.ID(installation), Egress: receiver}
	dispatcher, err := queue.NewRiver(worker.QueuePool(), worker.DispatchBinder, queue.RiverConfig{NotificationHandler: handler.Deliver})
	require(t, err)
	return ctx, operationNoticeLab{admin, work.ID(org), worker, receiver, handler, dispatcher}
}

func TestOperationNotificationHolds(t *testing.T) {
	ctx, lab := newOperationNoticeLab(t)
	_, err := lab.admin.Exec(ctx, `INSERT INTO codename.notification_channels (org_id,id,name,endpoint,event_types,enabled)
		SELECT $1,gen_random_uuid(),channel,$2, CASE channel
			WHEN 'specific' THEN ARRAY['example.codename.deployment.held']
			WHEN 'generic' THEN ARRAY['example.codename.operation.held']
			WHEN 'unrelated' THEN ARRAY['example.codename.backup.held','example.codename.deployment.failed']
			ELSE ARRAY['example.codename.deployment.held','example.codename.operation.held'] END,
			channel <> 'disabled'
		FROM unnest(ARRAY['specific','both','generic','unrelated','disabled']) AS channel`, lab.org, notificationURL)
	require(t, err)
	op := newFixtureID(t)
	_, err = lab.admin.Exec(ctx, `INSERT INTO codename.operations (org_id,id,project_id,environment_id,plan_id,plan_digest,
		actor_id,subject_kind,subject_id,action,scope_kind,authority,authority_ref,trust_generation,policy_generation,phase,reason)
		SELECT org_id,$1,project_id,environment_id,id,plan_digest,actor_id,subject_kind,subject_id,action,
			'environment','managed',actor_id,trust_generation,base_policy_generation,'Held','policy-changed'
		FROM codename.change_plans`, op)
	require(t, err)

	// Rewriting the reason never starts another incident. A rolled-back
	// resume and hold must not leave a notice either.
	tx, err := lab.admin.Begin(ctx)
	require(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "SET LOCAL ROLE codename_worker; SET LOCAL search_path=codename,pg_catalog")
	require(t, err)
	_, err = tx.Exec(ctx, "SELECT set_config('app.org_id',$1,true),set_config('app.installation_id',$2,true)", lab.org.String(), lab.handler.Installation.String())
	require(t, err)
	update := func(phase, reason string) {
		t.Helper()
		result, updateErr := tx.Exec(ctx, `UPDATE operations SET phase=$2::operation_phase,reason=nullif($3,''),
			finished_at=CASE WHEN $2::operation_phase='Succeeded' THEN clock_timestamp() END WHERE id=$1`, op, phase, reason)
		require(t, updateErr)
		if result.RowsAffected() != 1 {
			t.Fatal("operation not visible to worker")
		}
	}
	update("Held", "result-unknown")
	_, err = tx.Exec(ctx, "SAVEPOINT before_resume")
	require(t, err)
	update("Prepare", "")
	update("Held", "policy-changed")
	_, err = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT before_resume")
	require(t, err)
	update("Prepare", "")
	update("Held", "risk-escalated")
	update("Succeeded", "")
	require(t, tx.Commit(ctx))

	// The operation is now successful. Both original facts must survive,
	// with the same event ID for channels that selected the same type.
	_, batch, err := lab.worker.NextDispatchBatch(ctx, time.Second)
	require(t, err)
	if len(batch) != 6 {
		t.Fatalf("expected 2 holds on 3 channels, got %d notices", len(batch))
	}
	seen := make(map[work.ID]int)
	for _, ref := range batch {
		var kind string
		require(t, lab.admin.QueryRow(ctx, `SELECT CASE WHEN c.name='generic' THEN 'example.codename.operation.held'
			ELSE 'example.codename.deployment.held' END FROM codename.outbox b JOIN codename.notification_channels c
			ON c.id::text=b.payload->>'channel' AND b.org_id=c.org_id WHERE b.id=$1`, ref.OutboxID).Scan(&kind))
		require(t, lab.dispatcher.Dispatch(ctx, ref))
		for range 2 {
			_, err = lab.handler.Deliver(ctx, ref)
			require(t, err)
		}
		var event observability.CloudEvent
		require(t, json.Unmarshal(lab.receiver.receive(t, op, kind), &event))
		seen[event.ID]++
		if len(lab.receiver.bodies) != 0 {
			t.Fatal("replaying a dispatch sent another hold")
		}
	}
	if len(seen) != 4 {
		t.Fatalf("expected two distinct events of each type, got %v", seen)
	}
	for id, count := range seen {
		if count > 2 {
			t.Fatalf("event %s spans more than one hold", id)
		}
	}
}

func TestOperationNotifications(t *testing.T) {
	ctx, lab := newOperationNoticeLab(t)
	admin, org, worker := lab.admin, lab.org, lab.worker
	receiver, handler, dispatcher := lab.receiver, lab.handler, lab.dispatcher

	op := newFixtureID(t)
	_, err := admin.Exec(ctx, `INSERT INTO codename.operations (org_id,id,project_id,environment_id,plan_id,plan_digest,
		actor_id,subject_kind,subject_id,action,scope_kind,authority,authority_ref,trust_generation,policy_generation)
		SELECT org_id,$1,project_id,environment_id,id,plan_digest,actor_id,subject_kind,subject_id,action,
			'environment','managed',actor_id,trust_generation,base_policy_generation FROM codename.change_plans`, op)
	require(t, err)
	_, err = admin.Exec(ctx, `INSERT INTO codename.notification_channels (org_id,id,name,endpoint,event_types,enabled)
		SELECT z.id,gen_random_uuid(),channel,$1, CASE channel
			WHEN 'unrelated' THEN ARRAY['example.codename.backup.failed']
			WHEN 'river' THEN ARRAY['example.codename.operation.failed']
			ELSE ARRAY['example.codename.deployment.failed','example.codename.operation.failed'] END,
			channel <> 'disabled'
		FROM codename.organizations z CROSS JOIN unnest(ARRAY['disabled','unrelated','river','retry','limit','race','crash','changed','off','permanent']) AS channel`, notificationURL)
	require(t, err)

	tx, err := admin.Begin(ctx)
	require(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "UPDATE codename.operations SET phase='Failed', finished_at=clock_timestamp() WHERE id=$1", op)
	require(t, err)
	var pending stringID
	require(t, tx.QueryRow(ctx, "SELECT id::text FROM codename.outbox WHERE operation_id=$1 LIMIT 1", op).Scan(&pending))
	require(t, dispatcher.Dispatch(ctx, ports.DispatchRef{OrganizationID: org, OutboxID: work.ID(pending)}))
	_, batch, err := worker.NextDispatchBatch(ctx, time.Second)
	require(t, err)
	if len(batch) != 0 {
		t.Fatal("dispatched an uncommitted failure")
	}
	require(t, tx.Rollback(ctx))
	var count int
	require(t, admin.QueryRow(ctx, "SELECT count(*) FROM codename.outbox").Scan(&count))
	if count != 0 {
		t.Fatal("rollback retained an outbox notice")
	}

	failure := ports.SupplyWorkRef{Organization: org, Operation: ports.OperationID(op), TrustGeneration: 1}
	require(t, worker.RejectConflictingSupply(ctx, failure))
	require(t, worker.RejectConflictingSupply(ctx, failure))
	_, batch, err = worker.NextDispatchBatch(ctx, time.Second)
	require(t, err)
	if len(batch) != 8 {
		t.Fatalf("expected eight matching active channels, got %d", len(batch))
	}
	refs := map[string]ports.DispatchRef{}
	for _, ref := range batch {
		var name string
		require(t, admin.QueryRow(ctx, `SELECT c.name FROM codename.outbox b JOIN codename.notification_channels c
			ON c.org_id=b.org_id AND c.id::text=b.payload->>'channel' WHERE b.org_id=$1 AND b.id=$2`, org, ref.OutboxID).Scan(&name))
		refs[name] = ref
		require(t, dispatcher.Dispatch(ctx, ref))
		require(t, dispatcher.Dispatch(ctx, ref))
	}
	require(t, admin.QueryRow(ctx, `SELECT count(*) FROM codename_queue.river_job
		WHERE queue='notifications' AND kind='operation.notification' AND NOT (args::text LIKE '%https://%')`).Scan(&count))
	if count != len(batch) {
		t.Fatalf("published %d jobs for %d channels", count, len(batch))
	}
	checkNotificationAttempts(t, ctx, admin, worker, handler, receiver, refs, op)

	run, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- dispatcher.Consume(run, func(context.Context, ports.DispatchNotice) error {
			t.Error("operation notification routed to step handler")
			return nil
		})
	}()
	defer func() { stop(); require(t, <-done) }()
	receiver.receive(t, op, "example.codename.operation.failed")
	deadline := time.Now().Add(10 * time.Second)
	for {
		require(t, admin.QueryRow(ctx, "SELECT count(*) FROM codename_queue.river_job WHERE state='completed'").Scan(&count))
		if count == len(batch) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("River completed only %d notifications", count)
		}
		time.Sleep(25 * time.Millisecond)
	}
	var delivered, rejected, pendingRows, events int
	require(t, admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE outcome='delivered'),count(*) FILTER (WHERE outcome='failed'),
		count(*) FILTER (WHERE outcome='pending'),(SELECT count(*) FROM codename.domain_events) FROM codename.notification_deliveries`).
		Scan(&delivered, &rejected, &pendingRows, &events))
	if len(receiver.bodies) != 0 || delivered != 4 || rejected != 6 || pendingRows != 0 || events != 2 {
		t.Fatalf("delivery totals %d/%d/%d, events %d, duplicates %d", delivered, rejected, pendingRows, events, len(receiver.bodies))
	}
}

func checkNotificationAttempts(t *testing.T, ctx context.Context, admin *pgx.Conn, worker *postgres.Store,
	handler bootstrap.OperationNotifications, receiver *localNotifications, refs map[string]ports.DispatchRef, op work.ID) {
	t.Helper()
	other := refs["race"]
	other.OrganizationID = newFixtureID(t)
	if delay, err := handler.Deliver(ctx, other); err != nil || delay != 0 || len(receiver.bodies) != 0 {
		t.Fatalf("unexpected cross-organization delivery: %v %v", delay, err)
	}
	deliver := func(name string, want time.Duration) {
		t.Helper()
		delay, err := handler.Deliver(ctx, refs[name])
		require(t, err)
		if delay != want {
			t.Fatalf("%s wait = %v, want %v", name, delay, want)
		}
	}
	expire := func(name string) {
		t.Helper()
		_, err := admin.Exec(ctx, `UPDATE codename.notification_deliveries d SET retry_at=clock_timestamp()-interval '1 second'
			FROM codename.notification_channels c WHERE c.name=$1 AND (c.org_id,c.id)=(d.org_id,d.channel_id) AND d.retry_at IS NOT NULL`, name)
		require(t, err)
	}
	const failed = "example.codename.deployment.failed"
	receiver.status.Store(503)
	deliver("retry", 10*time.Second)
	body := receiver.receive(t, op, failed)
	history := func(channel string) []sqlgen.ReadNotificationDeliveryHistoryRow {
		t.Helper()
		return notificationHistoryAsAPI(t, ctx, admin, refs[channel].OrganizationID, channel)
	}
	first := history("retry")
	if len(first) != 1 || !first[0].OperationID.Valid || first[0].OperationID.Bytes != op ||
		first[0].FailureCode != "http-503" || !first[0].NextRetryAt.Valid ||
		!first[0].NextRetryAt.Time.After(first[0].CreatedAt.Time) || first[0].EventType != failed {
		t.Fatalf("missing retry backoff: %+v", first)
	}
	// The same event can be in backoff on two channels independently.
	receiver.status.Store(429)
	deliver("limit", 10*time.Second)
	if !bytes.Equal(body, receiver.receive(t, op, failed)) {
		t.Fatal("channel changed the identity of a shared event")
	}
	if delay, err := handler.Deliver(ctx, refs["retry"]); err != nil || delay <= 0 || delay > 10*time.Second {
		t.Fatalf("early retry = %v %v", delay, err)
	}
	expire("retry")
	receiver.status.Store(200)
	deliver("retry", 0)
	if !bytes.Equal(body, receiver.receive(t, op, failed)) {
		t.Fatal("retry changed the event")
	}
	completed := history("retry")
	if len(completed) != 2 || completed[0].Outcome != "delivered" || completed[0].FailureCode != "" ||
		completed[0].EventID != first[0].EventID || completed[0].OperationID != first[0].OperationID ||
		completed[1].FailureCode != "http-503" ||
		completed[0].NextRetryAt.Valid || completed[1].NextRetryAt.Valid {
		t.Fatalf("stale retry after redelivery: %+v", completed)
	}
	deliver("retry", 0)
	receiver.status.Store(429)
	for _, wait := range []time.Duration{time.Minute, 0} {
		expire("limit")
		deliver("limit", wait)
		receiver.receive(t, op, failed)
	}
	deliver("limit", 0)
	receiver.status.Store(400)
	deliver("permanent", 0)
	receiver.receive(t, op, failed)
	deliver("permanent", 0)
	receiver.status.Store(204)
	_, err := admin.Exec(ctx, `UPDATE codename.notification_channels SET enabled=false WHERE name='off';
		UPDATE codename.notification_channels SET generation=generation+1 WHERE name='changed'`)
	require(t, err)
	deliver("off", 0)
	deliver("changed", 0)
	if len(receiver.bodies) != 0 {
		t.Fatal("unexpected duplicate, disabled, changed or terminal delivery")
	}

	claim, _, err := worker.BeginOperationNotification(ctx, refs["crash"])
	require(t, err)
	if rows := history("crash"); len(rows) != 1 || rows[0].Outcome != "pending" || rows[0].NextRetryAt.Valid {
		t.Fatalf("claim lease shown as retry: %+v", rows)
	}
	if delay, err := handler.Deliver(ctx, refs["crash"]); err != nil || delay <= 0 || len(receiver.bodies) != 0 {
		t.Fatalf("live claim ignored: %v %v", delay, err)
	}
	expire("crash")
	_, err = admin.Exec(ctx, "UPDATE codename.installations SET restore_locked=true")
	require(t, err)
	deliver("crash", time.Minute)
	deliver("crash", time.Minute)
	if _, err := worker.FinishOperationNotification(ctx, claim, postgres.NotificationResult{Outcome: runtime.OutcomeObserved}); !errors.Is(err, postgres.ErrFenceLost) {
		t.Fatalf("accepted expired acknowledgement while waiting for unlock: %v", err)
	}
	deliver("retry", 0)
	deliver("limit", 0)
	if len(receiver.bodies) != 0 {
		t.Fatal("sent a notification during restore")
	}
	_, err = admin.Exec(ctx, "UPDATE codename.installations SET restore_locked=false")
	require(t, err)
	deliver("crash", 0)
	if rows := history("crash"); len(rows) != 2 || rows[1].FailureCode != "lease-expired" || rows[1].NextRetryAt.Valid {
		t.Fatalf("lost lease history: %+v", rows)
	}
	if !bytes.Equal(body, receiver.receive(t, op, failed)) {
		t.Fatal("rescue changed the event")
	}
	if _, err := worker.FinishOperationNotification(ctx, claim, postgres.NotificationResult{Outcome: runtime.OutcomeObserved}); !errors.Is(err, postgres.ErrFenceLost) {
		t.Fatalf("expired claim accepted: %v", err)
	}
	checkConcurrentNotification(t, ctx, handler, receiver, refs["race"], op, failed)
}

func notificationHistoryAsAPI(t *testing.T, ctx context.Context, admin *pgx.Conn, org work.ID, channel string) []sqlgen.ReadNotificationDeliveryHistoryRow {
	t.Helper()
	tx, err := admin.Begin(ctx)
	require(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	var id pgtype.UUID
	var installation string
	require(t, tx.QueryRow(ctx, `SELECT c.id,z.installation_id::text FROM codename.notification_channels c
		JOIN codename.organizations z ON z.id=c.org_id WHERE c.org_id=$1 AND c.name=$2`, org, channel).Scan(&id, &installation))
	_, err = tx.Exec(ctx, "SET LOCAL ROLE codename_api; SET LOCAL search_path=codename,pg_catalog")
	require(t, err)
	_, err = tx.Exec(ctx, "SELECT set_config('app.org_id',$1,true),set_config('app.installation_id',$2,true)", org.String(), installation)
	require(t, err)
	rows, err := sqlgen.New(tx).ReadNotificationDeliveryHistory(ctx, sqlgen.ReadNotificationDeliveryHistoryParams{
		OrgID: pgtype.UUID{Bytes: org, Valid: true}, ChannelID: id, MaxAttempts: 3, HistoryLimit: ports.NotificationDeliveryHistoryLimit,
	})
	require(t, err)
	return rows
}

func checkConcurrentNotification(t *testing.T, ctx context.Context, handler bootstrap.OperationNotifications,
	receiver *localNotifications, ref ports.DispatchRef, op work.ID, kind string) {
	t.Helper()
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if _, err := handler.Deliver(ctx, ref); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	receiver.receive(t, op, kind)
	if len(receiver.bodies) != 0 {
		t.Fatal("concurrent workers sent duplicate requests")
	}
}

func checkBackupFailureNotification(t *testing.T, ctx context.Context, admin *pgx.Conn, store *postgres.Store,
	dispatcher *queue.River, scope model.ScopeRef, op work.ID) {
	t.Helper()
	var outbox stringID
	require(t, admin.QueryRow(ctx, `SELECT id::text FROM codename.outbox
		WHERE org_id=$1 AND operation_id=$2 AND event_kind='operation.notification'`, scope.OrganizationID, op).Scan(&outbox))
	ref := ports.DispatchRef{OrganizationID: scope.OrganizationID, OutboxID: work.ID(outbox)}
	require(t, dispatcher.Dispatch(ctx, ref))
	receiver := newLocalNotifications(t)
	handler := bootstrap.OperationNotifications{Store: store, Installation: scope.InstallationID, Egress: receiver}
	for range 2 {
		delay, err := handler.Deliver(ctx, ref)
		require(t, err)
		if delay != 0 {
			t.Fatal("unexpected delay for a delivered backup notification")
		}
	}
	receiver.receive(t, op, "example.codename.backup.failed")
	if len(receiver.bodies) != 0 {
		t.Fatal("duplicate backup notification")
	}
}

func TestOperationNotificationRecovery(t *testing.T) {
	ctx, lab := newOperationNoticeLab(t)
	admin, org, installation := lab.admin, lab.org, lab.handler.Installation
	store, handler, dispatcher, receiver := lab.worker, lab.handler, lab.dispatcher, lab.receiver
	_, err := admin.Exec(ctx, `INSERT INTO codename.notification_channels (org_id,id,name,endpoint,event_types)
		VALUES ($1,gen_random_uuid(),'recovery',$2,ARRAY['example.codename.deployment.recovered'])`, org, notificationURL)
	require(t, err)

	// The API can insert an already-terminal operation in one transaction.
	insert := func(subject work.ID, action, phase string) work.ID {
		t.Helper()
		op := newFixtureID(t)
		tx, err := admin.Begin(ctx)
		require(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		_, err = tx.Exec(ctx, "SET LOCAL ROLE codename_api; SET LOCAL search_path=codename,pg_catalog")
		require(t, err)
		_, err = tx.Exec(ctx, "SELECT set_config('app.org_id',$1,true),set_config('app.installation_id',$2,true)", org.String(), installation.String())
		require(t, err)
		_, err = tx.Exec(ctx, `WITH plan AS (
			INSERT INTO change_plans (org_id,id,project_id,environment_id,actor_id,actor_kind,action,subject_kind,subject_id,
				input_digest,diff_digest,plan_digest,typed_input,sanitized_diff,base_generation,base_policy_generation,
				trust_generation,risk_level,impact,change_count,phase,expires_at)
			SELECT org_id,gen_random_uuid(),project_id,environment_id,actor_id,actor_kind,$1,
				CASE $1::text WHEN 'planBackupCreate' THEN 'BackupPolicy' WHEN 'planBackupVerify' THEN 'Backup'
					ELSE 'Application' END,$4,
				input_digest,diff_digest,plan_digest,typed_input,sanitized_diff,base_generation,base_policy_generation,
				trust_generation,risk_level,impact,change_count,'Applied',expires_at FROM change_plans LIMIT 1
			RETURNING *)
			INSERT INTO operations (org_id,id,project_id,environment_id,plan_id,plan_digest,actor_id,subject_kind,subject_id,
				action,scope_kind,authority,authority_ref,trust_generation,policy_generation,phase,finished_at)
			SELECT org_id,$2,project_id,environment_id,id,plan_digest,actor_id,subject_kind,subject_id,action,
				'environment','managed',actor_id,trust_generation,base_policy_generation,$3,clock_timestamp() FROM plan`, action, op, phase, subject)
		require(t, err)
		require(t, tx.Commit(ctx))
		return op
	}
	app := newFixtureID(t)
	insert(app, "planAppDeploy", "Succeeded")
	insert(app, "planAppDeploy", "Failed")
	insert(newFixtureID(t), "planAppDeploy", "Succeeded")
	insert(app, "planAppDeploy", "Cancelled")
	recovered := insert(app, "planReleaseRollback", "Succeeded")
	insert(app, "planAppDeploy", "Succeeded")
	insert(app, "planAppDeploy", "Failed")
	_, batch, err := store.NextDispatchBatch(ctx, time.Second)
	require(t, err)
	if len(batch) != 1 {
		t.Fatalf("expected only the first success after failure, received %d", len(batch))
	}
	require(t, dispatcher.Dispatch(ctx, batch[0]))
	_, err = admin.Exec(ctx, "UPDATE codename.installations SET restore_locked=true")
	require(t, err)
	delay, err := handler.Deliver(ctx, batch[0])
	require(t, err)
	if delay != time.Minute || len(receiver.bodies) != 0 {
		t.Fatal("delivery did not wait for restore unlock")
	}
	_, err = admin.Exec(ctx, "UPDATE codename.installations SET restore_locked=false")
	require(t, err)
	_, err = handler.Deliver(ctx, batch[0])
	require(t, err)
	receiver.receive(t, recovered, "example.codename.deployment.recovered")

	// Even with the same UUID, verification cannot recover archive creation.
	// A later success on another policy must not consume the recovery either.
	_, err = admin.Exec(ctx, `INSERT INTO codename.notification_channels (org_id,id,name,endpoint,event_types)
		VALUES ($1,gen_random_uuid(),'backup',$2,ARRAY['example.codename.backup.recovered'])`, org, notificationURL)
	require(t, err)
	policy := newFixtureID(t)
	insert(policy, "planBackupCreate", "PartiallyApplied")
	insert(policy, "planBackupVerify", "Succeeded")
	insert(newFixtureID(t), "planBackupCreate", "Succeeded")
	archive := insert(policy, "planBackupCreate", "Succeeded")
	insert(policy, "planBackupCreate", "Succeeded")
	var backupOutbox stringID
	var count int
	require(t, admin.QueryRow(ctx, `SELECT count(*) OVER (), id::text FROM codename.outbox
		WHERE event_kind='operation.notification' AND payload->>'type'='example.codename.backup.recovered'`).Scan(&count, &backupOutbox))
	if count != 1 {
		t.Fatalf("expected one backup recovery, got %d", count)
	}
	backupRef := ports.DispatchRef{OrganizationID: org, OutboxID: work.ID(backupOutbox)}
	require(t, dispatcher.Dispatch(ctx, backupRef))
	_, err = handler.Deliver(ctx, backupRef)
	require(t, err)
	receiver.receive(t, archive, "example.codename.backup.recovered")

	// Route operations recover per route and per action. A route-specific
	// type outranks the generic one, and a deployment subscription sees nothing.
	_, err = admin.Exec(ctx, `INSERT INTO codename.notification_channels (org_id,id,name,endpoint,event_types)
		VALUES ($1,gen_random_uuid(),'route',$2,ARRAY['example.codename.route.recovered',
			'example.codename.route.failed','example.codename.operation.failed'])`, org, notificationURL)
	require(t, err)
	route := newFixtureID(t)
	failedSet := insert(route, "planRouteSet", "Failed")
	insert(route, "planRouteDelete", "Succeeded")
	insert(newFixtureID(t), "planRouteSet", "Succeeded")
	recoveredSet := insert(route, "planRouteSet", "Succeeded")
	insert(route, "planRouteSet", "Succeeded")
	routeTypes := func(operation work.ID) (types []string) {
		rows, err := admin.Query(ctx, `SELECT payload->>'type' FROM codename.outbox
			WHERE operation_id=$1 AND event_kind='operation.notification' ORDER BY 1`, operation)
		require(t, err)
		defer rows.Close()
		for rows.Next() {
			var kind string
			require(t, rows.Scan(&kind))
			types = append(types, kind)
		}
		return types
	}
	if got := routeTypes(failedSet); len(got) != 1 || got[0] != "example.codename.route.failed" {
		t.Fatalf("route failure was queued as %v", got)
	}
	if got := routeTypes(recoveredSet); len(got) != 1 || got[0] != "example.codename.route.recovered" {
		t.Fatalf("route recovery was queued as %v", got)
	}
	var routeRecoveries int
	require(t, admin.QueryRow(ctx, `SELECT count(*) FROM codename.outbox
		WHERE event_kind='operation.notification' AND payload->>'type'='example.codename.route.recovered'`).Scan(&routeRecoveries))
	if routeRecoveries != 1 {
		t.Fatalf("expected one route recovery, got %d", routeRecoveries)
	}

	_, err = admin.Exec(ctx, `INSERT INTO codename.notification_channels (org_id,id,name,endpoint,event_types)
		VALUES ($1,gen_random_uuid(),'lifecycle',$2,ARRAY['example.codename.operation.queued',
			'example.codename.deployment.cancelled','example.codename.operation.cancelled'])`, org, notificationURL)
	require(t, err)
	cancelled := insert(app, "planAppDeploy", "Cancelled")
	// A queued fact is still deliverable after its terminal fact.
	for _, kind := range []string{"example.codename.deployment.cancelled", "example.codename.operation.queued"} {
		var id stringID
		require(t, admin.QueryRow(ctx, `SELECT id::text FROM codename.outbox WHERE operation_id=$1
			AND event_kind='operation.notification' AND payload->>'type'=$2`, cancelled, kind).Scan(&id))
		ref := ports.DispatchRef{OrganizationID: org, OutboxID: work.ID(id)}
		require(t, dispatcher.Dispatch(ctx, ref))
		for range 2 {
			_, err = handler.Deliver(ctx, ref)
			require(t, err)
		}
		receiver.receive(t, cancelled, kind)
		if len(receiver.bodies) != 0 {
			t.Fatalf("duplicate lifecycle event %s", kind)
		}
	}
}
