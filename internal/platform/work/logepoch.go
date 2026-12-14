package work

import "crypto/sha256"

// WorkloadLogEpoch is the spool epoch of one node's Docker workload log source; the node and the CP derive the
// same value, so no stored mapping from epoch to scope is needed. It is an RFC 9562 version 8 UUID.
func WorkloadLogEpoch(agent, application, service ID) ID {
	sum := sha256.New()
	sum.Write([]byte("codename/docker-workload-log-epoch/v1\x00"))
	sum.Write(agent[:])
	sum.Write(application[:])
	sum.Write(service[:])
	var epoch ID
	copy(epoch[:], sum.Sum(nil))
	epoch[6] = epoch[6]&0x0f | 0x80
	epoch[8] = epoch[8]&0x3f | 0x80
	return epoch
}
