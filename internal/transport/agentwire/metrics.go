package agentwire

import "slices"

// A peer that understands only the original server gauge message must not
// see any additional fields in the signed, canonical heartbeat.
func ServerNetworkNegotiated(capabilities []string) bool {
	return slices.Contains(capabilities, ServerMetricsCapability) &&
		slices.Contains(capabilities, ServerNetworkMetricsCapability)
}

func ServerMetricsAllowed(server bool, capabilities []string, sample *ServerMetrics) bool {
	if sample == nil {
		return true
	}
	if !server || !slices.Contains(capabilities, ServerMetricsCapability) {
		return false
	}
	return sample.NetworkRxBytes == nil && sample.NetworkTxBytes == nil || ServerNetworkNegotiated(capabilities)
}
