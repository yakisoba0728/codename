package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestProgressViewCollapsesRepeatedRecords(t *testing.T) {
	var out bytes.Buffer
	clock := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	view := &progressView{
		session: &session{language: "en"},
		out:     &out,
		now:     func() time.Time { return clock },
		start:   clock,
	}
	step2 := 2
	steps := []struct {
		after time.Duration
		phase client.OperationPhase
		step  *int
	}{
		{0, client.OperationPhaseQueued, nil},
		{3 * time.Second, client.OperationPhaseQueued, nil},
		{12 * time.Second, client.OperationPhaseBuild, &step2},
		{13 * time.Second, client.OperationPhaseBuild, &step2},
		{75 * time.Second, client.OperationPhaseBuild, nil},
	}
	for _, step := range steps {
		clock = view.start.Add(step.after)
		view.progress(step.phase, step.step)
	}
	const want = "00:00 Queued\n00:12 Build step 2\n01:15 Build\n"
	if out.String() != want {
		t.Errorf("progress lines = %q, want %q", out.String(), want)
	}
}

func TestProgressViewGapResetsCollapse(t *testing.T) {
	var out bytes.Buffer
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	view := &progressView{session: &session{language: "ko"}, out: &out, now: func() time.Time { return now }, start: now}
	for _, line := range []string{
		`{"kind":"progress","phase":"Queued"}`,
		`{"kind":"heartbeat"}`,
		`{"kind":"gap","reason":"free text is never echoed"}`,
		`{"kind":"progress","phase":"Queued"}`,
		`not json`,
	} {
		if n, err := view.Write([]byte(line + "\n")); err != nil || n != len(line)+1 {
			t.Fatalf("write %q = %d, %v", line, n, err)
		}
	}
	const want = "00:00 Queued\n00:00 일부 진행 기록을 건너뛰었습니다\n00:00 Queued\n"
	if out.String() != want {
		t.Errorf("progress lines = %q, want %q", out.String(), want)
	}
}
