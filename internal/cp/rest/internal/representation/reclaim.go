package representation

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// Keep one condition per step when possible. Group complete lines to fit
// the remaining conditions without displacing an operation failure.
func appendReclaimConditions(conditions []server.Condition, steps []ports.ReclaimStep) []server.Condition {
	const maxConditions = 64
	first := len(conditions)
	for len(steps) > 0 && len(conditions) < maxConditions {
		available := maxConditions - len(conditions)
		condition, n := reclaimCondition(steps, available)
		// Clients index conditions by type. Give each continuation the
		// physical number of its first step so the entries stay distinct.
		if len(conditions) > first {
			condition.Type += "." + strconv.FormatUint(uint64(steps[0].Step), 10)
		}
		conditions = append(conditions, condition)
		steps = steps[n:]
	}
	return conditions
}

func reclaimCondition(steps []ports.ReclaimStep, available int) (server.Condition, int) {
	const maxLength = 1024
	condition := server.Condition{Type: "CandidateReclaimed", Reason: "Reclaim" + string(steps[0].Result),
		Status: reclaimStatus(steps[0].Result)}
	group := (len(steps) + available - 1) / available
	var message strings.Builder
	n := 0
	for _, item := range steps[:group] {
		line := reclaimLine(item)
		if n > 0 {
			line = "\n" + line
		}
		// All fields are bounded ASCII. Reserve space for the overflow
		// count only when this is the last available condition.
		length := message.Len() + len(line)
		if available == 1 && n+1 < len(steps) {
			length += len(fmt.Sprintf("\n+%d more", len(steps)-n-1))
		}
		if length > maxLength {
			break
		}
		message.WriteString(line)
		n++
		condition.LastTransitionTime = item.At.UTC()
		if item.Result != steps[0].Result {
			condition.Reason, condition.Status = "ReclaimMixed", server.ConditionStatusUnknown
		}
	}
	if available == 1 && n < len(steps) {
		fmt.Fprintf(&message, "\n+%d more", len(steps)-n)
		condition.Reason, condition.Status = "ReclaimHistoryTruncated", server.ConditionStatusUnknown
	}
	condition.Message = new(message.String())
	return condition, n
}

func reclaimStatus(result ports.ReclaimResult) server.ConditionStatus {
	switch result {
	case ports.ReclaimSucceeded:
		return server.ConditionStatusTrue
	case ports.ReclaimFailed, ports.ReclaimRejected, ports.ReclaimSkipped:
		return server.ConditionStatusFalse
	case ports.ReclaimPending, ports.ReclaimReissuing, ports.ReclaimUnknown:
	}
	return server.ConditionStatusUnknown
}

func reclaimLine(step ports.ReclaimStep) string {
	ordinal, creator := "n/a", "unknown"
	if step.Ordinal != nil {
		ordinal = strconv.FormatUint(*step.Ordinal, 10)
	}
	if step.Creator != (work.ID{}) {
		creator = step.Creator.String()
	}
	return fmt.Sprintf("step %d attempt %d revision %s ordinal %s operation %s result %s",
		step.Step, step.Attempt, step.Revision, ordinal, creator, step.Result)
}
