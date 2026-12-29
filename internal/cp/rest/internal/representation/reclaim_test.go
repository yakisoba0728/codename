package representation

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestReclaimConditionsKeepDockerZeroAndKubernetesWithoutOrdinal(t *testing.T) {
	zero := uint64(0)
	steps := []ports.ReclaimStep{
		{Step: work.DockerReclaimStepBase, Attempt: 1, Ordinal: &zero, Result: ports.ReclaimRejected},
		{Step: work.DockerReclaimStepBase + 1, Attempt: 2, Creator: work.ID{7}, Result: ports.ReclaimSucceeded},
	}
	got := appendReclaimConditions(nil, steps)
	if len(got) != 2 || got[0].Status != server.ConditionStatusFalse || got[1].Status != server.ConditionStatusTrue ||
		!strings.Contains(*got[0].Message, "ordinal 0 operation unknown result Rejected") ||
		!strings.Contains(*got[1].Message, "ordinal n/a operation "+steps[1].Creator.String()+" result Succeeded") {
		t.Fatalf("reclaim conditions = %+v", got)
	}
}

func TestReclaimConditionsRespectOperationSchemaLimits(t *testing.T) {
	original := server.Condition{Type: "ExecutorAvailable", Reason: "ExecutorUnavailable", Status: server.ConditionStatusFalse}
	ordinal := uint64(math.MaxUint64)
	steps := make([]ports.ReclaimStep, 320)
	for i := range steps {
		steps[i] = ports.ReclaimStep{Step: work.DockerReclaimStepBase + work.StepNumber(i), Attempt: math.MaxUint32,
			Ordinal: &ordinal, Revision: work.ID{1}, Creator: work.ID{2}, Result: ports.ReclaimReissuing, At: time.Unix(int64(i), 0)}
	}
	steps[0].Result = ports.ReclaimSucceeded
	for _, size := range []int{0, 1, 63, 64, 128, 315, 320} {
		conditions := appendReclaimConditions([]server.Condition{original}, steps[:size])
		if len(conditions) > 64 || conditions[0] != original {
			t.Fatalf("%d reclaims displaced a condition or overflowed: %d", size, len(conditions))
		}
		lines := checkReclaimLines(t, conditions[1:])
		if size > 63 && (conditions[1].Status != server.ConditionStatusUnknown || conditions[1].Reason != "ReclaimMixed") {
			t.Fatalf("mixed results marked as successful: %+v", conditions[1])
		}
		if size == 320 {
			if len(lines) != 316 || lines[315] != "+5 more" || conditions[63].Reason != "ReclaimHistoryTruncated" {
				t.Fatalf("unexpected truncation for %d reclaims: %d lines", size, len(lines))
			}
			lines = lines[:315]
		} else if len(lines) != size {
			t.Fatalf("lost reclaim history: %d lines for %d steps", len(lines), size)
		}
		checkStepOrder(t, steps, lines)
	}
}

func TestReclaimConditionsFitShorterSteps(t *testing.T) {
	steps := make([]ports.ReclaimStep, 400)
	for i := range steps {
		steps[i] = ports.ReclaimStep{Step: work.DockerReclaimStepBase + work.StepNumber(i), Attempt: 2,
			Ordinal: new(uint64), Revision: work.ID{1}, Creator: work.ID{2}, Result: ports.ReclaimSucceeded}
	}
	lines := checkReclaimLines(t, appendReclaimConditions(nil, steps))
	if len(lines) != len(steps) {
		t.Fatalf("lost short lines: %d of %d", len(lines), len(steps))
	}
	checkStepOrder(t, steps, lines)
}

func checkReclaimLines(t *testing.T, conditions []server.Condition) []string {
	t.Helper()
	var lines []string
	seen := map[string]bool{}
	for i, c := range conditions {
		if seen[c.Type] || len(c.Type) > 64 || i == 0 && c.Type != "CandidateReclaimed" ||
			i > 0 && !strings.HasPrefix(c.Type, "CandidateReclaimed.") || c.Message == nil || utf8.RuneCountInString(*c.Message) > 1024 {
			t.Fatalf("invalid reclaim condition: %+v", c)
		}
		seen[c.Type] = true
		lines = append(lines, strings.Split(*c.Message, "\n")...)
	}
	return lines
}

func checkStepOrder(t *testing.T, steps []ports.ReclaimStep, lines []string) {
	t.Helper()
	for i, line := range lines {
		if line != reclaimLine(steps[i]) {
			t.Fatalf("out of order or incomplete reclaim at %d: %s", i, line)
		}
	}
}
