package gateway

import (
	"testing"

	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func TestServerMetricsRequireNegotiation(t *testing.T) {
	l := live{mode: agentwire.Normal, hello: &agentwire.Hello{TargetKind: agentwire.ServerTarget},
		checkpoint: &agentwire.HelloResult{SessionId: "current", EnrollmentGeneration: 1, TrustGeneration: 2}}
	h := &agentwire.Heartbeat{SessionId: "current", Sequence: 2, EnrollmentGeneration: 1, TrustGeneration: 2}
	if !validHeartbeat(l, h, 1) {
		t.Fatal("legacy heartbeat refused")
	}
	h.ServerMetrics = &agentwire.ServerMetrics{}
	if validHeartbeat(l, h, 1) {
		t.Fatal("unnegotiated metrics accepted")
	}
	l.checkpoint.Capabilities = []string{agentwire.ServerMetricsCapability}
	if !validHeartbeat(l, h, 1) {
		t.Fatal("negotiated server heartbeat refused")
	}
	h.ServerMetrics.NetworkRxBytes = new(int64(0))
	if validHeartbeat(l, h, 1) {
		t.Fatal("unnegotiated network totals accepted")
	}
	l.checkpoint.Capabilities = []string{agentwire.ServerNetworkMetricsCapability}
	if validHeartbeat(l, h, 1) {
		t.Fatal("network counters accepted without base metrics")
	}
	l.checkpoint.Capabilities = append(l.checkpoint.Capabilities, agentwire.ServerMetricsCapability)
	if !validHeartbeat(l, h, 1) {
		t.Fatal("negotiated network heartbeat refused")
	}
	l.hello.TargetKind = agentwire.ClusterTarget
	if validHeartbeat(l, h, 1) {
		t.Fatal("cluster connector reported server metrics")
	}
}
