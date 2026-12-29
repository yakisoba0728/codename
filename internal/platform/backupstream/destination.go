package backupstream

import (
	"crypto/sha256"
	"encoding/json"

	"github.com/codename-dev/codename/internal/platform/work"
)

// WorkloadDestination is the non-secret portion of an approved storage
// configuration. The agent receives only this view, never the S3 credentials.
// Rotation is independent of changes to the destination or verification key.
type WorkloadDestination struct {
	Installation work.ID `json:"installation"`
	Organization work.ID `json:"organization"`
	Endpoint     string  `json:"endpoint"`
	Bucket       string  `json:"bucket"`
	Prefix       string  `json:"prefix"`
	Region       string  `json:"region"`
	KeySHA256    string  `json:"verificationKeySHA256"`
}

func (d WorkloadDestination) Digest() string {
	raw, _ := json.Marshal(d)
	return work.Digest(sha256.Sum256(append([]byte("codename/workload-destination/1\x00"), raw...))).String()
}
