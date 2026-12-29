package cli

import (
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

// Select only metadata. A ready reference alone does not mean its latest
// version can be used for a given purpose.
type secretSelection struct {
	Kind     string                `json:"kind"`
	Metadata client.ScopedMetadata `json:"metadata"`
	Status   struct {
		Phase              string     `json:"phase"`
		Purpose            string     `json:"purpose"`
		ObservedGeneration int64      `json:"observedGeneration"`
		Version            int        `json:"version"`
		VersionRef         client.UID `json:"versionRef"`
		NeedsReview        bool       `json:"needsReview"`
		PlatformGenerated  *bool      `json:"platformGenerated"`
	} `json:"status"`
}

func inspectSecret(r reply, guard protector, org, id client.UID) (secretSelection, error) {
	item, err := reviewedResource[secretSelection](r, guard)
	if err != nil {
		return item, err
	}
	m := item.Metadata
	if item.Kind != "SecretRef" || m.Uid != id || m.Org == nil || *m.Org != org || m.Generation < 1 {
		return secretSelection{}, issue(errcode.PLATFORM001, "response", "")
	}
	return item, nil
}

func (s secretSelection) usable(purpose string) bool {
	v := s.Status
	if v.Phase != "Ready" || v.Version < 1 || v.NeedsReview || v.ObservedGeneration != s.Metadata.Generation ||
		v.PlatformGenerated != nil && *v.PlatformGenerated {
		return false
	}
	// Legacy workload APIs use SecretRef IDs and validate the purpose when
	// pinning the revision. New servers always return platformGenerated,
	// even when withholding the version because it is no longer usable.
	if purpose == "runtime" && v.PlatformGenerated == nil && v.Purpose == "" && v.VersionRef == (client.UID{}) {
		return true
	}
	return v.Purpose == purpose && v.VersionRef != (client.UID{}) && v.VersionRef != s.Metadata.Uid
}
