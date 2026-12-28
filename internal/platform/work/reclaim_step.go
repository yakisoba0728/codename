package work

// A rollout reclaims the instances an earlier failed run could not retire
// before it prepares a target. Each reclaim is its own physical step, placed
// after the private pull band and decoded to the logical Prepare it precedes
// (failed-candidate follow-up ruling R-4). The approved four-step layout is
// unchanged.
const (
	DockerReclaimStepBase = DockerPullStepLimit
	// DockerReclaimPerTarget bounds the instances one rollout reclaims per
	// target. The next rollout takes the rest.
	DockerReclaimPerTarget = 4
	// DockerReclaimLogicalLimit is the first logical Prepare step with no
	// reclaim band. Such a target reclaims nothing.
	DockerReclaimLogicalLimit = 2048
	DockerReclaimStepLimit    = DockerReclaimStepBase + DockerReclaimLogicalLimit*DockerReclaimPerTarget
)

// DockerReclaimStep returns the physical step of the index-th reclaim before
// the target whose logical Prepare is logical.
func DockerReclaimStep(logical StepNumber, index int) (StepNumber, bool) {
	if logical >= DockerReclaimLogicalLimit || index < 0 || index >= DockerReclaimPerTarget {
		return 0, false
	}
	return DockerReclaimStepBase + logical*DockerReclaimPerTarget + StepNumber(index), true
}

// ParseDockerReclaimStep decodes a reclaim step to the logical Prepare it
// precedes and its position among that target's reclaims.
func ParseDockerReclaimStep(step StepNumber) (logical StepNumber, index int, ok bool) {
	if step < DockerReclaimStepBase || step >= DockerReclaimStepLimit {
		return 0, 0, false
	}
	position := step - DockerReclaimStepBase
	return position / DockerReclaimPerTarget, int(position % DockerReclaimPerTarget), true
}
