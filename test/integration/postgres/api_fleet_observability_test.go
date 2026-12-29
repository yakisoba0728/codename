//go:build integration

package postgres_test

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

func TestPostgresFleetServerObservability(t *testing.T) {
	ctx, admin, dsns := migratedPostgres(t)
	f := startSupplyFixture(t, ctx, admin, dsns, nil)
	path := f.orgPath + "/servers"
	check := func(phase server.CommonPhase, want *server.ResourceMetrics) *server.ServerStatus {
		t.Helper()
		var one server.Server
		var page server.ServerPage
		f.call(t, false, "GET", path+"/"+f.builder.String(), f.bearer, nil, 200, &one)
		f.call(t, false, "GET", path+"?role=builder", f.bearer, nil, 200, &page)
		if len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], one) {
			t.Fatalf("list and get differ: %+v vs %+v", page.Items, one)
		}
		if one.Status == nil {
			t.Fatal("missing server status")
		}
		if one.Status.Phase != phase || !reflect.DeepEqual(one.Status.Metrics, want) {
			t.Fatalf("got status %+v metrics %+v, want %s %+v", one.Status, one.Status.Metrics, phase, want)
		}
		return one.Status
	}
	org, id := f.org.String(), f.builder.String()
	history := func() *server.ServerMetricsHistory {
		t.Helper()
		var one server.Server
		f.call(t, false, "GET", path+"/"+id+"?includeMetricsHistory=true", f.bearer, nil, 200, &one)
		return one.Status.MetricsHistory
	}
	target, agent := newFixtureID(t), newFixtureID(t)
	f.exec(t, `INSERT INTO codename.targets(org_id,id,runtime,server_id) VALUES($1,$2,'docker',$3)`, org, target.String(), id)
	f.exec(t, `INSERT INTO codename.agents(org_id,id,target_id,approved_roles,public_key_fingerprint,
        delivery_public_key,enrollment_generation,trust_generation,last_seen_at)
        VALUES($1,$2,$3,'{builder}',sha256('node'),sha256('delivery'),1,1,now())`, org, agent.String(), target.String())
	check(server.CommonPhasePending, nil)
	f.exec(t, `UPDATE codename.agents SET approved_at=now() WHERE org_id=$1 AND id=$2`, org, agent.String())
	f.exec(t, `INSERT INTO codename.agent_certificates(org_id,agent_id,serial,trust_generation,enrollment_generation,
        certificate_chain_der,issued_at,expires_at) VALUES($1,$2,'serial',1,1,'leaf',now(),now()+interval '1 hour')`, org, agent.String())
	check(server.CommonPhaseUnknown, nil)

	signer, err := postgres.Open(ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	t.Cleanup(signer.Close)
	scope := postgres.AgentScope{Installation: f.installation, Org: f.org, Agent: agent}
	update := func(fn func(*postgres.AgentTx) error) error { return signer.InAgentTx(ctx, scope, false, fn) }
	cp := postgres.AgentCheckpointRow{Instance: newFixtureID(t), Session: newFixtureID(t)}
	open := func() {
		t.Helper()
		require(t, update(func(tx *postgres.AgentTx) error {
			if err := tx.SaveCheckpoint(ctx, postgres.AgentIdentityRow{Trust: 1, Enrollment: 1}, cp); err != nil {
				return err
			}
			return tx.OpenSession(ctx, cp.Session, netip.MustParseAddr("127.0.0.1"))
		}))
	}
	beat := func(sequence uint64, metrics ports.FleetServerMetrics) error {
		return update(func(tx *postgres.AgentTx) error {
			if err := tx.RecordObservationWatermarks(ctx, cp.Session, sequence, nil, time.Now().Add(25*time.Second), metrics); err != nil {
				return err
			}
			return tx.RecordJournalProof(ctx, cp.Session, 1, 1, 0)
		})
	}
	open()
	check(server.CommonPhaseUnknown, nil)
	at := time.Now().UTC().Add(-time.Second).Truncate(time.Microsecond)
	sample := ports.FleetServerMetrics{ObservedAt: at, CPUMillicores: new(int64(0)), MemoryBytes: new(int64(1 << 34)), DiskBytes: new(int64(1 << 40))}
	want := &server.ResourceMetrics{ObservedAt: at, CpuMillicores: new(0), MemoryBytes: new(1 << 34), DiskBytes: new(1 << 40)}
	require(t, beat(1, sample))
	if !errors.Is(beat(1, ports.FleetServerMetrics{}), errcode.AGENT003) {
		t.Fatal("replayed heartbeat changed the sample")
	}
	state := check(server.CommonPhaseReady, want)
	if state.LastSeenAt == nil || state.LastSeenAt.Before(at) {
		t.Fatalf("missing receive time: %v", state.LastSeenAt)
	}
	// Capabilities come only from what the live session confirmed. Nothing
	// observes architecture, the data path or ports yet.
	if state.Capabilities != nil || state.Architecture != nil || state.DataReachable != nil || state.Ports != nil {
		t.Fatalf("unobserved fields were filled: %+v", state)
	}
	require(t, update(func(tx *postgres.AgentTx) error {
		return tx.ConfirmWorkloadCapabilities(ctx, cp.Session, false, true, false, false, false)
	}))
	confirmed := map[string]server.Capability{"rollout.restart": {Supported: true}}
	if state := check(server.CommonPhaseReady, want); state.Capabilities == nil || !reflect.DeepEqual(*state.Capabilities, confirmed) {
		t.Fatalf("confirmed capabilities = %v", state.Capabilities)
	}
	// A fresher legacy session on the same server must not inherit another
	// agent's sample. Once its certificate is revoked, prefer the live peer.
	primary := cp
	scope.Agent = newFixtureID(t)
	cp = postgres.AgentCheckpointRow{Instance: newFixtureID(t), Session: newFixtureID(t)}
	f.exec(t, `INSERT INTO codename.agents(org_id,id,target_id,approved_roles,public_key_fingerprint,
        delivery_public_key,enrollment_generation,trust_generation,approved_at,last_seen_at)
        VALUES($1,$2,$3,'{builder}',sha256('secondary'),sha256('other'),1,1,now(),now())`, org, scope.Agent.String(), target.String())
	f.exec(t, `INSERT INTO codename.agent_certificates(org_id,agent_id,serial,trust_generation,enrollment_generation,
        certificate_chain_der,issued_at,expires_at) VALUES($1,$2,'second',1,1,'leaf',now(),now()+interval '1 hour')`, org, scope.Agent.String())
	open()
	check(server.CommonPhaseReady, want)
	require(t, beat(1, ports.FleetServerMetrics{}))
	check(server.CommonPhaseReady, nil)
	if h := history(); h == nil || h.LastObservedAt != nil || len(h.Points) != 0 {
		t.Fatal("selected peer inherited readings from a different agent")
	}
	f.exec(t, `UPDATE codename.agent_certificates SET revoked_at=now() WHERE org_id=$1 AND agent_id=$2`, org, scope.Agent.String())
	check(server.CommonPhaseReady, want)
	if h := history(); h == nil || h.LastObservedAt == nil || !h.LastObservedAt.Equal(at) {
		t.Fatal("the live agent lost its history")
	}
	f.exec(t, `UPDATE codename.agents SET revoked_at=now() WHERE org_id=$1 AND id=$2`, org, scope.Agent.String())
	cp, scope.Agent = primary, agent

	f.exec(t, `UPDATE codename.servers SET isolation_degraded=true WHERE org_id=$1 AND id=$2`, org, id)
	if len(check(server.CommonPhaseDegraded, want).Conditions) != 1 {
		t.Fatal("isolation condition was lost")
	}
	f.exec(t, `UPDATE codename.servers SET isolation_degraded=false WHERE org_id=$1 AND id=$2`, org, id)
	f.exec(t, `UPDATE codename.agent_progress_checkpoints SET server_metrics_observed_at=now()-interval '31 seconds'
        WHERE org_id=$1 AND agent_id=$2`, org, agent.String())
	check(server.CommonPhaseReady, nil)
	require(t, beat(2, sample))
	check(server.CommonPhaseReady, want)
	earlier := sample
	earlier.ObservedAt = at.Add(-time.Second)
	require(t, beat(3, earlier))
	check(server.CommonPhaseReady, nil)
	require(t, beat(4, sample))
	// A legacy signer can advance the heartbeat without rewriting the metric columns.
	f.exec(t, `UPDATE codename.agent_progress_checkpoints SET session_heartbeat_at=now()
        WHERE org_id=$1 AND agent_id=$2`, org, agent.String())
	check(server.CommonPhaseReady, nil)
	require(t, beat(5, sample))
	f.exec(t, `UPDATE codename.agent_progress_checkpoints SET observation_lease_until=now() WHERE org_id=$1 AND agent_id=$2`, org, agent.String())
	check(server.CommonPhaseLost, nil)
	require(t, beat(6, sample))
	f.exec(t, `UPDATE codename.agent_progress_checkpoints
        SET session_heartbeat_at=now()-interval '40 seconds', session_live_until=now()-interval '10 seconds'
        WHERE org_id=$1 AND agent_id=$2`, org, agent.String())
	check(server.CommonPhaseLost, nil)

	if state := check(server.CommonPhaseLost, nil); state.Capabilities != nil {
		t.Fatalf("a lost server showed capabilities %v", *state.Capabilities)
	}

	cp.Session = newFixtureID(t)
	open()
	check(server.CommonPhaseUnknown, nil)
	require(t, beat(1, ports.FleetServerMetrics{}))
	if state := check(server.CommonPhaseReady, nil); state.Capabilities != nil {
		t.Fatalf("a new session inherited capabilities %v", *state.Capabilities)
	}
	sample.CPUMillicores = nil
	want.CpuMillicores = nil
	require(t, beat(2, sample))
	check(server.CommonPhaseReady, want)
	require(t, update(func(tx *postgres.AgentTx) error { return tx.CloseSession(ctx, cp.Session) }))
	if check(server.CommonPhaseLost, nil).LastSeenAt == nil {
		t.Fatal("last verified contact missing after close")
	}
	cp.Session = newFixtureID(t)
	open()
	require(t, beat(1, sample))
	f.exec(t, `UPDATE codename.agents SET enrollment_generation=2 WHERE org_id=$1 AND id=$2`, org, agent.String())
	check(server.CommonPhaseUnknown, nil)
	if history() != nil {
		t.Fatal("superseded enrollment was exposed")
	}
	f.exec(t, `UPDATE codename.agents SET revoked_at=now() WHERE org_id=$1 AND id=$2`, org, agent.String())
	check(server.CommonPhasePending, nil)
	f.exec(t, `UPDATE codename.servers SET decommissioned_at=now() WHERE org_id=$1 AND id=$2`, org, id)
	check(server.CommonPhaseDecommissioned, nil)
	if history() != nil {
		t.Fatal("decommissioned server retained accessible readings")
	}
}
