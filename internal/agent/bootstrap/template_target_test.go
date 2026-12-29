package bootstrap

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestTemplateTargetRequiresAnEnrolledWorkloadOwner(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{{}, {"--state-dir", "."}, {"--body", "private-canary"}, {"--state-dir", t.TempDir()}} {
		out.Reset()
		if Run(t.Context(), append([]string{"template-target"}, args...), &out) == 0 || strings.Contains(out.String(), "private-canary") {
			t.Fatal("accepted a supplied payload, an unregistered node or printed input")
		}
	}
	out.Reset()
	if Run(t.Context(), []string{"template-target", "--help"}, &out) != 0 || !strings.Contains(out.String(), templateTargetUsage) {
		t.Fatal("missing target report help")
	}
}

func TestTemplateTargetSignsObservedFactsForOneEnrollment(t *testing.T) {
	f := newInstallFixture(t)
	f.authority.phase = "issued"
	f.expect(f.args(), f.token(), 0, "enrolled as agent")
	before := f.served()
	var out bytes.Buffer
	observe := func(_ context.Context, path string) (work.TemplateEngine, error) {
		if path != f.spec["DockerSocket"] {
			t.Fatal("observation did not use the enrolled node socket")
		}
		return work.TemplateEngine{Architecture: runtime.GOARCH, OS: "linux", CPUs: 2, MemoryBytes: 2 << 30}, nil
	}
	if err := writeTemplateTarget(t.Context(), f.dir, &out, observe); err != nil {
		t.Fatal(err)
	}
	if before != f.served() || bytes.Contains(out.Bytes(), f.authority.token) || strings.Contains(out.String(), f.dir) {
		t.Fatal("target report performed a remote lookup or leaked private data")
	}
	var report work.TemplateTargetReport
	if err := json.Unmarshal(out.Bytes(), &report, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if fp, err := report.Verify(time.Now()); err != nil || !strings.HasPrefix(fp, "sha256:") ||
		report.Observation.Enrollment != 1 || report.Observation.Target.String() != enrollTarget ||
		report.Observation.Product == "" || !slices.Contains(report.Observation.Capabilities, work.DockerRevisionCapability) {
		t.Fatal("missing enrollment binding")
	}
	for _, at := range []time.Time{report.Observation.Observed.Add(-time.Minute), report.Observation.Observed.Add(work.TemplateTargetLifetime)} {
		if _, err := report.Verify(at); !errors.Is(err, work.ErrTemplateTarget) {
			t.Fatal("accepted a stale or future observation")
		}
	}
	report.Observation.Engine.CPUs++
	if _, err := report.Verify(time.Now()); !errors.Is(err, work.ErrTemplateTarget) {
		t.Fatal("ignored altered observation")
	}
}
