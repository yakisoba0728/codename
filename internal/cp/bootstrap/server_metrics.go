package bootstrap

import (
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func withServerMetrics(c agentwire.Compatibility) agentwire.Compatibility {
	if !slices.Contains(c.Capabilities, agentwire.ServerMetricsCapability) {
		c.Capabilities = append(slices.Clone(c.Capabilities), agentwire.ServerMetricsCapability)
	}
	return c
}

// Both signer paths call this after verifying the signed session heartbeat.
// Missing or unusable telemetry must not prevent a lease renewal.
func heartbeatServerMetrics(beat *agentwire.Heartbeat, now time.Time) ports.FleetServerMetrics {
	sample := beat.GetServerMetrics()
	if sample.GetObservedAt().CheckValid() != nil {
		return ports.FleetServerMetrics{}
	}
	observed := sample.ObservedAt.AsTime()
	if !observed.After(now.Add(-30*time.Second)) || observed.After(now.Add(5*time.Second)) {
		return ports.FleetServerMetrics{}
	}
	valid := func(v *int64) *int64 {
		if v == nil || *v < 0 {
			return nil
		}
		return v
	}
	cpu, memory, disk := valid(sample.CpuMillicores), valid(sample.MemoryBytes), valid(sample.DiskBytes)
	if cpu == nil && memory == nil && disk == nil {
		return ports.FleetServerMetrics{}
	}
	return ports.FleetServerMetrics{ObservedAt: observed, CPUMillicores: cpu, MemoryBytes: memory, DiskBytes: disk}
}
