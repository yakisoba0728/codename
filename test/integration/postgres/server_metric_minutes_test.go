//go:build integration

package postgres_test

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

type serverMetricLab struct {
	*supplyFixture
	signer      *postgres.Store
	scope       postgres.AgentScope
	cp          postgres.AgentCheckpointRow
	path, query string
}

// Exercise the signer and authenticated reads independently of a running console.
func TestPostgresServerMetricMinutes(t *testing.T) {
	ctx, admin, dsns := migratedPostgres(t)
	f := startSupplyFixture(t, ctx, admin, dsns, nil)
	org, id := f.org.String(), f.builder.String()
	target, agent := newFixtureID(t), newFixtureID(t)
	f.exec(t, `INSERT INTO codename.targets(org_id,id,runtime,server_id) VALUES($1,$2,'docker',$3)`, org, target.String(), id)
	f.exec(t, `INSERT INTO codename.agents(org_id,id,target_id,approved_roles,public_key_fingerprint,
        delivery_public_key,enrollment_generation,trust_generation,approved_at,last_seen_at)
        VALUES($1,$2,$3,'{builder}',sha256('node'),sha256('delivery'),1,1,now(),now())`, org, agent.String(), target.String())
	f.exec(t, `INSERT INTO codename.agent_certificates(org_id,agent_id,serial,trust_generation,enrollment_generation,
        certificate_chain_der,issued_at,expires_at) VALUES($1,$2,'serial',1,1,'leaf',now(),now()+interval '1 hour')`, org, agent.String())

	signer, err := postgres.Open(ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	t.Cleanup(signer.Close)
	scope := postgres.AgentScope{Installation: f.installation, Org: f.org, Agent: agent}
	path := f.orgPath + "/servers/" + id
	query := path + "?includeMetricsHistory=true"
	lab := &serverMetricLab{supplyFixture: f, signer: signer, scope: scope, cp: postgres.AgentCheckpointRow{Instance: newFixtureID(t)}, path: path, query: query}
	f.call(t, false, "GET", query, "", nil, 401, nil)
	f.call(t, false, "GET", strings.Replace(query, org, f.other.String(), 1), f.bearer, nil, 404, nil)
	lab.open(t, true)
	if h := lab.read(t).MetricsHistory; len(h.Points) != 0 || h.LastObservedAt != nil {
		t.Fatal("made up readings before first heartbeat")
	}
	at := time.Now().UTC().Add(-4 * time.Second).Truncate(time.Microsecond)
	sample := ports.FleetServerMetrics{ObservedAt: at, CPUMillicores: new(int64(0)), MemoryBytes: new(int64(123)),
		NetworkRXBytes: new(int64(0)), NetworkTXBytes: new(int64(1 << 34))}
	lab.checkFirstSample(t, sample)
	lab.checkNewSession(t, sample)
	lab.checkWrap(t, sample, dsns["api"])
	f.exec(t, `UPDATE codename.agent_certificates SET revoked_at=now() WHERE org_id=$1 AND agent_id=$2`, org, agent.String())
	if lab.detail(t, query).MetricsHistory != nil {
		t.Fatal("revoked certificate retained history access")
	}
}

func (f *serverMetricLab) update(fn func(*postgres.AgentTx) error) error {
	return f.signer.InAgentTx(f.ctx, f.scope, false, fn)
}

func (f *serverMetricLab) open(t *testing.T, network bool) {
	ctx := f.ctx
	t.Helper()
	f.cp.Session = newFixtureID(t)
	require(t, f.update(func(tx *postgres.AgentTx) error {
		if err := tx.SaveCheckpoint(ctx, postgres.AgentIdentityRow{Trust: 1, Enrollment: 1}, f.cp); err != nil {
			return err
		}
		if network {
			if err := tx.ConfirmServerNetworkMetrics(ctx, f.cp.Session); err != nil {
				return err
			}
		}
		return tx.OpenSession(ctx, f.cp.Session, netip.MustParseAddr("127.0.0.1"))
	}))
}

func (f *serverMetricLab) beat(sequence uint64, sample ports.FleetServerMetrics) error {
	ctx := f.ctx
	return f.update(func(tx *postgres.AgentTx) error {
		if err := tx.RecordObservationWatermarks(ctx, f.cp.Session, sequence, nil, time.Now().Add(25*time.Second), sample); err != nil {
			return err
		}
		return tx.RecordJournalProof(ctx, f.cp.Session, 1, 1, 0)
	})
}

func (f *serverMetricLab) detail(t *testing.T, url string) *server.ServerStatus {
	t.Helper()
	var one server.Server
	f.call(t, false, "GET", url, f.bearer, nil, 200, &one)
	if one.Status == nil {
		t.Fatal("no server status")
	}
	return one.Status
}

func (f *serverMetricLab) read(t *testing.T) *server.ServerStatus {
	t.Helper()
	status := f.detail(t, f.query)
	h := status.MetricsHistory
	if h == nil || h.Points == nil || len(h.Points) > 60 || !h.WindowEnd.Equal(h.WindowEnd.Truncate(time.Minute)) {
		t.Fatalf("missing or unbounded minute window: %+v", h)
	}
	start := h.WindowEnd.Add(-time.Hour)
	for _, p := range h.Points {
		if p.Minute.Before(start) || !p.Minute.Before(h.WindowEnd) {
			t.Fatal("unsorted or stale minute")
		}
		start = p.Minute.Add(time.Minute)
	}
	return status
}

func latestServerMinute(t *testing.T, h *server.ServerMetricsHistory) server.ServerMetricsMinute {
	t.Helper()
	for i := len(h.Points) - 1; i >= 0; i-- {
		if h.Points[i].Sample != nil {
			return h.Points[i]
		}
	}
	t.Fatal("missing accepted reading")
	return server.ServerMetricsMinute{}
}

func (f *serverMetricLab) checkFirstSample(t *testing.T, sample ports.FleetServerMetrics) {
	t.Helper()
	at := sample.ObservedAt
	require(t, f.beat(1, sample))
	if !errors.Is(f.beat(1, ports.FleetServerMetrics{}), errcode.AGENT003) {
		t.Fatal("accepted a replay")
	}
	// Neither lists nor existing detail clients opt into history or new fields.
	var page server.ServerPage
	f.call(t, false, "GET", f.orgPath+"/servers?role=builder", f.bearer, nil, 200, &page)
	if len(page.Items) != 1 {
		t.Fatal("missing builder")
	}
	for _, s := range []*server.ServerStatus{page.Items[0].Status, f.detail(t, f.path), f.detail(t, f.path+"?includeMetricsHistory=false")} {
		if s == nil || s.MetricsHistory != nil || s.Metrics == nil || s.Metrics.NetworkRxBytes != nil || s.Metrics.NetworkTxBytes != nil {
			t.Fatalf("changed legacy representation: %+v", s)
		}
	}
	s := f.read(t)
	p := latestServerMinute(t, s.MetricsHistory)
	if p.HadGap || p.ClockAnomaly || p.PreviousSession || p.SessionChanged || s.MetricsHistory.LastObservedAt == nil || !s.MetricsHistory.LastObservedAt.Equal(at) {
		t.Fatalf("incorrect first minute: %+v", p)
	}
	for _, m := range []*server.ResourceMetrics{s.Metrics, p.Sample} {
		if m == nil || m.CpuMillicores == nil || *m.CpuMillicores != 0 || m.MemoryBytes == nil || *m.MemoryBytes != 123 || m.DiskBytes != nil ||
			m.NetworkRxBytes == nil || *m.NetworkRxBytes != 0 || m.NetworkTxBytes == nil || *m.NetworkTxBytes != 1<<34 {
			t.Fatalf("lost field presence: %+v", m)
		}
	}
}

func (f *serverMetricLab) checkNewSession(t *testing.T, sample ports.FleetServerMetrics) {
	t.Helper()
	at := sample.ObservedAt
	// Simulate a pre-upgrade signer having written the current gauge and
	// heartbeat. Even a first post-upgrade gap must keep that live bound.
	f.exec(t, `UPDATE codename.agent_progress_checkpoints SET server_metric_floor_session=NULL,server_metric_floor_at=NULL
        WHERE org_id=$1 AND agent_id=$2`, f.org.String(), f.scope.Agent.String())
	require(t, f.beat(2, ports.FleetServerMetrics{}))
	earlier := sample
	earlier.ObservedAt = at.Add(-time.Second)
	require(t, f.beat(3, earlier))
	s := f.read(t)
	last := s.MetricsHistory.Points[len(s.MetricsHistory.Points)-1]
	if !last.HadGap || !last.ClockAnomaly || s.Metrics != nil || !latestServerMinute(t, s.MetricsHistory).Sample.ObservedAt.Equal(at) {
		t.Fatal("missing and regressed samples must not move the floor, fabricate live status or erase the last good sample")
	}
	// An old agent can reconnect without inheriting network negotiation or
	// the previous session's watermark, even if its clock is behind.
	f.open(t, false)
	if s = f.read(t); s.Metrics != nil || !latestServerMinute(t, s.MetricsHistory).PreviousSession {
		t.Fatal("previous session reported as current")
	}
	earlier.CPUMillicores = nil
	require(t, f.beat(1, earlier))
	s = f.read(t)
	p := latestServerMinute(t, s.MetricsHistory)
	if !p.SessionChanged || p.PreviousSession || !p.Sample.ObservedAt.Equal(earlier.ObservedAt) || p.Sample.CpuMillicores != nil ||
		p.Sample.NetworkRxBytes != nil || p.Sample.NetworkTxBytes != nil || s.Metrics == nil || s.Metrics.NetworkTxBytes != nil {
		t.Fatalf("session or field leakage: %+v", p)
	}
	require(t, f.update(func(tx *postgres.AgentTx) error { return tx.CloseSession(f.ctx, f.cp.Session) }))
	if s = f.read(t); s.Phase != server.CommonPhaseLost || s.Metrics != nil || s.MetricsHistory.LastObservedAt == nil {
		t.Fatal("lost session must show history without claiming a live sample")
	}
}

func (f *serverMetricLab) checkWrap(t *testing.T, sample ports.FleetServerMetrics, apiDSN string) {
	t.Helper()
	org, id := f.org.String(), f.builder.String()
	f.checkServerMetricRing(t, apiDSN)
	// The minute can advance between the insert and GET.
	if h := f.read(t).MetricsHistory; len(h.Points) < 59 {
		t.Fatalf("full ring lost samples: %d", len(h.Points))
	}
	f.exec(t, `UPDATE codename.server_metric_minutes SET minute_at=minute_at-interval '2 hours',
        received_at=received_at-interval '2 hours',observed_at=observed_at-interval '2 hours'
        WHERE org_id=$1 AND server_id=$2`, org, id)
	if h := f.read(t).MetricsHistory; len(h.Points) != 0 || h.LastObservedAt == nil {
		t.Fatal("expired snapshots must not enter the chart, but the latest retained timestamp should remain")
	}
	f.open(t, true)
	sample.ObservedAt = time.Now().UTC().Truncate(time.Microsecond)
	require(t, f.beat(1, sample))
	h := f.read(t).MetricsHistory
	if len(h.Points) != 1 || h.Points[0].Sample == nil || h.Points[0].HadGap || h.Points[0].ClockAnomaly {
		t.Fatal("reused slot retained expired flags or measurements")
	}
	var count int
	require(t, f.admin.QueryRow(f.ctx, `SELECT count(*) FROM codename.server_metric_minutes WHERE org_id=$1 AND server_id=$2`, org, id).Scan(&count))
	if count != 60 {
		t.Fatalf("ring has %d slots after wrap", count)
	}
}

// Fill every slot without sleeping or changing any clock.
func (f *supplyFixture) checkServerMetricRing(t *testing.T, apiDSN string) {
	t.Helper()
	org, id := f.org.String(), f.builder.String()
	f.exec(t, `WITH seed AS (
         SELECT * FROM codename.server_metric_minutes WHERE org_id=$1 AND server_id=$2 ORDER BY received_at DESC LIMIT 1
       ), minutes AS (
         SELECT date_trunc('minute',statement_timestamp(),'UTC')-i*interval '1 minute' AS m
         FROM generate_series(0,59) i
       )
       INSERT INTO codename.server_metric_minutes
         (org_id,server_id,slot,minute_at,received_at,target_id,agent_id,enrollment_generation,trust_generation,
          session_id,observed_at,memory_bytes,had_gap,clock_anomaly,session_changed)
         SELECT org_id,server_id,extract(minute FROM m AT TIME ZONE 'UTC')::smallint,m,m,target_id,agent_id,
                enrollment_generation,trust_generation,session_id,m,77,true,true,true
         FROM seed CROSS JOIN minutes
       ON CONFLICT (org_id,server_id,slot) DO UPDATE SET minute_at=excluded.minute_at,received_at=excluded.received_at,
         observed_at=excluded.observed_at,memory_bytes=77,had_gap=true,clock_anomaly=true,session_changed=true`, org, id)
	conn := connect(t, f.ctx, apiDSN)
	tx, err := conn.Begin(f.ctx)
	require(t, err)
	defer func() { _ = tx.Rollback(f.ctx) }()
	_, err = tx.Exec(f.ctx, "SET LOCAL ROLE codename_api")
	require(t, err)
	for tenant, want := range map[string]int{org: 60, f.other.String(): 0} {
		_, err := tx.Exec(f.ctx, `SELECT set_config('app.org_id',$1,true)`, tenant)
		require(t, err)
		var count int
		require(t, tx.QueryRow(f.ctx, `SELECT count(*) FROM codename.server_metric_minutes WHERE server_id=$1`, id).Scan(&count))
		if count != want {
			t.Fatalf("RLS showed %d rows, want %d", count, want)
		}
	}
}
