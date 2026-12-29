package bootstrap

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func TestHeartbeatServerMetrics(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, sample := range []*agentwire.ServerMetrics{
		nil,
		{ObservedAt: agentwire.Timestamp(now)},
		{ObservedAt: agentwire.Timestamp(now), MemoryBytes: new(int64(-1))},
	} {
		if got := heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now); got != (ports.FleetServerMetrics{}) {
			t.Fatalf("invalid sample was retained: %v", sample)
		}
	}
	for _, sample := range []*agentwire.ServerMetrics{
		{MemoryBytes: new(int64(100))},
		{ObservedAt: agentwire.Timestamp(now.Add(-30 * time.Second)), CpuMillicores: new(int64(100))},
		{ObservedAt: agentwire.Timestamp(now.Add(5*time.Second + 1)), DiskBytes: new(int64(100))},
	} {
		if got := heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now); got != (ports.FleetServerMetrics{ClockAnomaly: true}) {
			t.Fatal("invalid timestamp must be distinguishable from an absent reading")
		}
	}
	sample := &agentwire.ServerMetrics{ObservedAt: agentwire.Timestamp(now), MemoryBytes: new(int64(0)), DiskBytes: new(int64(-1))}
	got := heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now)
	if !got.ObservedAt.Equal(now) || got.MemoryBytes == nil || *got.MemoryBytes != 0 || got.DiskBytes != nil || got.CPUMillicores != nil {
		t.Fatalf("partial reading lost its field presence: %+v", got)
	}
	sample.NetworkRxBytes, sample.NetworkTxBytes = new(int64(0)), new(int64(1<<32))
	got = heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now)
	if got.NetworkRXBytes == nil || *got.NetworkRXBytes != 0 || got.NetworkTXBytes == nil || *got.NetworkTXBytes != 1<<32 {
		t.Fatal("network totals did not survive the signed heartbeat")
	}
	sample.NetworkTxBytes = new(int64(-1))
	got = heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now)
	if got.NetworkRXBytes != nil || got.NetworkTXBytes != nil || got.MemoryBytes == nil {
		t.Fatal("incomplete network pair or lost memory reading")
	}
	sample.DiskBytes, sample.NetworkTxBytes = new(int64(1<<53)), new(int64(1<<53))
	got = heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now)
	if got.NetworkRXBytes != nil || got.NetworkTXBytes != nil || got.DiskBytes == nil || *got.DiskBytes != 1<<53 {
		t.Fatal("counter overflow must not change existing int64 gauges")
	}
}

func TestServerMetricsCompatibility(t *testing.T) {
	base := agentwire.DockerCompatibility()
	hello := &agentwire.Hello{}
	withServerMetrics(base).Apply(hello)
	_, legacy, ok := metricsCompatibility(base, false).Negotiate(hello)
	if !ok || agentwire.ServerNetworkNegotiated(legacy) {
		t.Fatal("legacy gateway negotiated new counters")
	}
	_, all, ok := withServerMetrics(base).Negotiate(hello)
	if !ok || !agentwire.ServerNetworkNegotiated(all) {
		t.Fatal("new peer did not negotiate network totals")
	}
	metricsCompatibility(base, false).Apply(hello)
	_, legacy, ok = withServerMetrics(base).Negotiate(hello)
	if !ok || agentwire.ServerNetworkNegotiated(legacy) {
		t.Fatal("legacy agent negotiated new counters")
	}
}
