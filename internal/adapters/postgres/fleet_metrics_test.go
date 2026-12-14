package postgres

import (
	"testing"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestFleetServerMetricsChecksSkewAtHeartbeatReceipt(t *testing.T) {
	received := time.Unix(1000, 0).UTC()
	observed := received.Add(5*time.Second + time.Microsecond)
	row := sqlgen.ReadFleetServersRow{
		ConnectionState:   string(ports.FleetConnectionConnected),
		LastSeenAt:        timestamp(received),
		MetricsAt:         timestamp(observed),
		ServerMemoryBytes: pgtype.Int8{Valid: true, Int64: 0},
	}
	// A later query can return this timestamp even though it was too far
	// ahead when the heartbeat arrived.
	if got := fleetServerMetrics(row); got != nil {
		t.Fatalf("future sample became visible without a new heartbeat: %+v", got)
	}
	row.LastSeenAt = timestamp(received.Add(time.Microsecond))
	got := fleetServerMetrics(row)
	if got == nil || !got.ObservedAt.Equal(observed) || got.MemoryBytes == nil || *got.MemoryBytes != 0 ||
		got.CPUMillicores != nil || got.DiskBytes != nil {
		t.Fatalf("partial sample at the five-second boundary = %+v", got)
	}
}

func TestFleetServerMetricsOmitsRetainedValues(t *testing.T) {
	now := timestamp(time.Unix(1000, 0))
	row := sqlgen.ReadFleetServersRow{
		LastSeenAt: now, MetricsAt: now, ServerCpuMillicores: pgtype.Int8{Valid: true, Int64: 250},
	}
	for _, state := range []ports.FleetConnection{ports.FleetConnectionPending, ports.FleetConnectionUnknown, ports.FleetConnectionLost} {
		row.ConnectionState = string(state)
		if got := fleetServerMetrics(row); got != nil {
			t.Errorf("%s peer retained metrics: %+v", state, got)
		}
	}
	row.ConnectionState = string(ports.FleetConnectionConnected)
	row.DecommissionedAt = now
	if got := fleetServerMetrics(row); got != nil {
		t.Errorf("decommissioned server retained metrics: %+v", got)
	}
	row.DecommissionedAt = pgtype.Timestamptz{}
	// The query clears only metrics_at when the sample expires or the
	// heartbeat receipt no longer matches the stored sample.
	row.MetricsAt = pgtype.Timestamptz{}
	if got := fleetServerMetrics(row); got != nil {
		t.Errorf("expired sample retained metrics: %+v", got)
	}
}
