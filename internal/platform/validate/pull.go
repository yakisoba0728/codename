package validate

import (
	"strconv"
	"strings"
)

// PullHeadNumber recognizes GitHub's canonical PR head refs. Branch names
// (including a branch named refs/pull/1/head) are handled separately.
func PullHeadNumber(ref string) (int, bool) {
	number, ok := strings.CutPrefix(ref, "refs/pull/")
	if !ok {
		return 0, false
	}
	number, ok = strings.CutSuffix(number, "/head")
	if !ok || len(number) == 0 || len(number) > 10 || number[0] < '1' || number[0] > '9' {
		return 0, false
	}
	n, err := strconv.ParseUint(number, 10, 31)
	if err != nil {
		return 0, false
	}
	return int(n), true
}
