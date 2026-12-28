package workcodec

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestDockerRevisionBindsSignedReadiness(t *testing.T) {
	input := dockerVolumeInput()
	input.Volumes, input.Availability = nil, ""
	legacy, raw, err := PrepareDockerRevision(input)
	if err != nil {
		t.Fatal(err)
	}
	base, err := DecodeEnvelopeInput(raw)
	if err != nil || base.GetEnsureRevision().GetSettings() != nil {
		t.Fatal("changed the legacy revision encoding")
	}
	input.Readiness = work.HTTPReadiness{Path: "/ready", IntervalSeconds: 10, TimeoutSeconds: 3}
	signed, raw, err := PrepareDockerRevision(input)
	if err != nil || legacy.Digest == signed.Digest {
		t.Fatal("readiness was omitted from the signed input")
	}
	approved, err := DecodeEnvelopeInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	check := approved.GetEnsureRevision().GetSettings().GetReadiness()
	if check.GetHttpPath() != "/ready" || check.GetPort() != input.Port || check.GetIntervalSeconds() != 10 || check.GetTimeoutSeconds() != 3 {
		t.Fatalf("wrong signed readiness: %v", check)
	}
	input.Readiness.Path = "/other"
	if other, _, err := PrepareDockerRevision(input); err != nil || other.Digest == signed.Digest {
		t.Fatal("a changed path must change the signed input")
	}
	input.Readiness.Path = "/not/../ready"
	if _, _, err := PrepareDockerRevision(input); !errors.Is(err, ErrNonCanonical) {
		t.Fatal("invalid HTTP target was signed")
	}
}
