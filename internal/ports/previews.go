package ports

import (
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
)

type PullRequestLookupKey struct {
	Organization ID
	Source       SourceConnectionRef
	Number       int
}

// PullRequestObservation is a pull request as re-read from the provider under
// the lookup fence taken before the read. HeadRepositoryID is zero when the
// head repository no longer exists.
type PullRequestObservation struct {
	Organization, Delivery ID
	Source                 SourceConnectionRef
	Fence                  work.Generation
	Failed                 bool
	Number                 int
	Open                   bool
	BaseRepositoryID       int64
	HeadRepositoryID       int64
	BaseBranch, Head       string
	At                     time.Time
}

// PreviewSecretRef is a runtime secret version bound to a preview from the
// preview group's dedicated variables environment.
type PreviewSecretRef struct {
	Key        string
	Binding    SecretVersionRef
	Generation work.Generation
}

// ValidPreviewRuntimeKeys keeps one service's file-only bindings within its
// delivery limit. The generated KEY_FILE names cannot shadow another key.
func ValidPreviewRuntimeKeys(keys []string) bool {
	if len(keys) > 64 {
		return false
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if !ValidSecretKey(key) || seen[key] {
			return false
		}
		seen[key] = true
	}
	for _, key := range keys {
		if seen[key+"_FILE"] {
			return false
		}
	}
	return true
}
