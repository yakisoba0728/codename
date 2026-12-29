package rest

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/ports"
)

func TestFleetServerHistoryPreservesLiveStatus(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	metrics := &ports.FleetServerMetrics{ObservedAt: at, DiskBytes: new(int64(0)), NetworkRXBytes: new(int64(0)), NetworkTXBytes: new(int64(29))}
	p := ports.FleetServerMetricsMinute{Minute: at.Truncate(time.Minute), Sample: metrics, SessionChanged: true, HadGap: true}
	history := &ports.FleetServerMetricsHistory{WindowEnd: p.Minute.Add(time.Minute), LastObservedAt: &at, Points: []ports.FleetServerMetricsMinute{p}}
	row := ports.FleetServer{Connection: ports.FleetConnectionConnected, Metrics: metrics, MetricsHistory: history}
	status := fleetServerView(ports.TenantScope{}, row).Status
	if status.MetricsHistory != nil || status.Metrics == nil || status.Metrics.NetworkTxBytes != nil {
		t.Fatal("default representation expanded with optional detail")
	}
	attachServerHistory(status, history)
	if status.MetricsHistory == nil || len(status.MetricsHistory.Points) != 1 || !status.MetricsHistory.Points[0].HadGap ||
		!status.MetricsHistory.Points[0].SessionChanged || status.Metrics.NetworkRxBytes == nil || *status.Metrics.NetworkRxBytes != 0 ||
		status.Metrics.NetworkTxBytes == nil || *status.Metrics.NetworkTxBytes != 29 {
		t.Fatal("lost live counters or history flags")
	}

	for _, tc := range []struct {
		label    string
		live     *server.ResourceMetrics
		previous bool
	}{
		{"lost", nil, false},
		{"different timestamp", &server.ResourceMetrics{ObservedAt: at.Add(time.Second), DiskBytes: new(0)}, false},
		{"different reading", &server.ResourceMetrics{ObservedAt: at, DiskBytes: new(1)}, false},
		{"different presence", &server.ResourceMetrics{ObservedAt: at}, false},
		{"same timestamp, old session", serverGauges(metrics), true},
	} {
		history.Points[0].PreviousSession = tc.previous
		next := &server.ServerStatus{Metrics: tc.live}
		attachServerHistory(next, history)
		if next.MetricsHistory == nil || next.Metrics != tc.live || next.Metrics != nil && next.Metrics.NetworkRxBytes != nil {
			t.Fatalf("historical reading leaked into current values: %s", tc.label)
		}
	}
	history.Points = make([]ports.FleetServerMetricsMinute, 61)
	status = &server.ServerStatus{}
	attachServerHistory(status, history)
	if status.MetricsHistory != nil {
		t.Fatal("unbounded history accepted")
	}
}
