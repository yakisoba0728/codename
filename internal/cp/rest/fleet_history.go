package rest

import (
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/ports"
)

func serverGauges(m *ports.FleetServerMetrics) *server.ResourceMetrics {
	if m == nil || m.ObservedAt.IsZero() {
		return nil
	}
	return &server.ResourceMetrics{ObservedAt: m.ObservedAt, CpuMillicores: fleetMetric(m.CPUMillicores),
		MemoryBytes: fleetMetric(m.MemoryBytes), DiskBytes: fleetMetric(m.DiskBytes)}
}

func sameGauge(a, b *int) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

// Only the opt-in detail projection calls this. Existing list and detail
// clients continue receiving their original representation and version.
func attachServerHistory(status *server.ServerStatus, history *ports.FleetServerMetricsHistory) {
	if history == nil || len(history.Points) > 60 || history.WindowEnd.IsZero() {
		return
	}
	out := &server.ServerMetricsHistory{WindowEnd: history.WindowEnd, LastObservedAt: history.LastObservedAt,
		Points: make([]server.ServerMetricsMinute, 0, len(history.Points))}
	for _, p := range history.Points {
		sample := serverGauges(p.Sample)
		if sample != nil {
			rx, tx := fleetMetric(p.Sample.NetworkRXBytes), fleetMetric(p.Sample.NetworkTXBytes)
			if rx != nil && tx != nil {
				sample.NetworkRxBytes, sample.NetworkTxBytes = rx, tx
			}
		}
		out.Points = append(out.Points, server.ServerMetricsMinute{Minute: p.Minute, Sample: sample,
			HadGap: p.HadGap, ClockAnomaly: p.ClockAnomaly, PreviousSession: p.PreviousSession, SessionChanged: p.SessionChanged})
		// Never promote a historical reading to live status. Only complete
		// a fresh, same-session sample with its own negotiated counters.
		if current := status.Metrics; current != nil && sample != nil && !p.PreviousSession && current.ObservedAt.Equal(sample.ObservedAt) &&
			sameGauge(current.CpuMillicores, sample.CpuMillicores) && sameGauge(current.MemoryBytes, sample.MemoryBytes) &&
			sameGauge(current.DiskBytes, sample.DiskBytes) {
			current.NetworkRxBytes, current.NetworkTxBytes = sample.NetworkRxBytes, sample.NetworkTxBytes
		}
	}
	status.MetricsHistory = out
}
