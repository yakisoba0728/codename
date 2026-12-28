package work

import (
	"encoding/json"
	"errors"
	"slices"
)

const (
	OCIApprovalArtifactType = "application/vnd.codename.oci-approval.v1+json"
	OCIApprovalAnnotation   = "example.codename.oci-approval.v1"
)

// OCIApprovalSubject is the versioned signing contract shared by the offline
// CI tool and registry verifier. Field order matters. Digest is a JSON array
// of 32 integers in v1, not a string or base64-encoded slice.
type OCIApprovalSubject struct {
	Organization, Registry ID
	Generation             Generation
	Repository             string
	Digest                 Digest
	Platforms              []string
}

func (subject OCIApprovalSubject) SigningInput() ([]byte, error) {
	if subject.Organization == (ID{}) || subject.Registry == (ID{}) ||
		subject.Generation == 0 || subject.Repository == "" || subject.Digest == (Digest{}) ||
		len(subject.Platforms) == 0 || len(subject.Platforms) > 2 {
		return nil, errors.New("incomplete registry approval subject")
	}
	subject.Platforms = slices.Clone(subject.Platforms)
	slices.Sort(subject.Platforms)
	body, err := json.Marshal(subject)
	if err != nil {
		return nil, err
	}
	return append([]byte("codename/registry-image/v1\x00"), body...), nil
}

type OCIApproval struct {
	Platforms []string
	Signature []byte
}
