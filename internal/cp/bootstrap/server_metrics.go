package bootstrap

import (
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func withServerMetrics(c agentwire.Compatibility) agentwire.Compatibility {
	return metricsCompatibility(c, true)
}

func metricsCompatibility(c agentwire.Compatibility, network bool) agentwire.Compatibility {
	if !slices.Contains(c.Capabilities, agentwire.ServerMetricsCapability) {
		c.Capabilities = append(slices.Clone(c.Capabilities), agentwire.ServerMetricsCapability)
	}
	if network && !slices.Contains(c.Capabilities, agentwire.ServerNetworkMetricsCapability) {
		c.Capabilities = append(slices.Clone(c.Capabilities), agentwire.ServerNetworkMetricsCapability)
	} else if !network && slices.Contains(c.Capabilities, agentwire.ServerNetworkMetricsCapability) {
		c.Capabilities = slices.DeleteFunc(slices.Clone(c.Capabilities), func(capability string) bool {
			return capability == agentwire.ServerNetworkMetricsCapability
		})
	}
	return c
}

// Both signer paths call this after verifying the signed session heartbeat.
// Missing or unusable telemetry must not prevent a lease renewal.
func heartbeatServerMetrics(beat *agentwire.Heartbeat, now time.Time) ports.FleetServerMetrics {
	sample := beat.GetServerMetrics()
	if sample == nil {
		return ports.FleetServerMetrics{}
	}
	if sample.GetObservedAt().CheckValid() != nil {
		return ports.FleetServerMetrics{ClockAnomaly: true}
	}
	observed := sample.ObservedAt.AsTime()
	if !observed.After(now.Add(-30*time.Second)) || observed.After(now.Add(5*time.Second)) {
		return ports.FleetServerMetrics{ClockAnomaly: true}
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
	result := ports.FleetServerMetrics{ObservedAt: observed, CPUMillicores: cpu, MemoryBytes: memory, DiskBytes: disk}
	rx, tx := valid(sample.NetworkRxBytes), valid(sample.NetworkTxBytes)
	if rx != nil && tx != nil && *rx <= 1<<53-1 && *tx <= 1<<53-1 {
		result.NetworkRXBytes, result.NetworkTXBytes = rx, tx
	}
	return result
}
