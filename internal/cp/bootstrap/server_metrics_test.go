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
		nil, {MemoryBytes: new(int64(100))},
		{ObservedAt: agentwire.Timestamp(now)},
		{ObservedAt: agentwire.Timestamp(now.Add(-30 * time.Second)), CpuMillicores: new(int64(100))},
		{ObservedAt: agentwire.Timestamp(now.Add(5*time.Second + 1)), DiskBytes: new(int64(100))},
		{ObservedAt: agentwire.Timestamp(now), MemoryBytes: new(int64(-1))},
	} {
		if got := heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now); got != (ports.FleetServerMetrics{}) {
			t.Fatalf("invalid sample was retained: %v", sample)
		}
	}
	sample := &agentwire.ServerMetrics{ObservedAt: agentwire.Timestamp(now), MemoryBytes: new(int64(0)), DiskBytes: new(int64(-1))}
	got := heartbeatServerMetrics(&agentwire.Heartbeat{ServerMetrics: sample}, now)
	if !got.ObservedAt.Equal(now) || got.MemoryBytes == nil || *got.MemoryBytes != 0 || got.DiskBytes != nil || got.CPUMillicores != nil {
		t.Fatalf("partial reading lost its field presence: %+v", got)
	}
}
