package work

import "testing"

func TestReclaimBandIsDisjointFromTheOtherBands(t *testing.T) {
	if DockerReclaimStepBase < DockerPullStepLimit {
		t.Fatalf("reclaim band starts inside the pull band: %d", DockerReclaimStepBase)
	}
	if DockerReclaimStepLimit > DockerSecretStepBase {
		t.Fatalf("reclaim band reaches the secret band: %d", DockerReclaimStepLimit)
	}
	for _, step := range []StepNumber{0, 1, 4096, DockerPullStepBase, DockerPullStepLimit - 1, DockerSecretStepBase} {
		if _, _, ok := ParseDockerReclaimStep(step); ok {
			t.Fatalf("step %d decoded as a reclaim", step)
		}
	}
}

func TestReclaimStepRoundTrips(t *testing.T) {
	seen := map[StepNumber]bool{}
	for _, logical := range []StepNumber{0, 1, 4, 6, 1000, DockerReclaimLogicalLimit - 1} {
		for index := range DockerReclaimPerTarget {
			step, ok := DockerReclaimStep(logical, index)
			if !ok || seen[step] {
				t.Fatalf("logical %d index %d: step %d ok=%v", logical, index, step, ok)
			}
			seen[step] = true
			gotLogical, gotIndex, ok := ParseDockerReclaimStep(step)
			if !ok || gotLogical != logical || gotIndex != index {
				t.Fatalf("step %d decoded to %d/%d ok=%v", step, gotLogical, gotIndex, ok)
			}
		}
	}
}

func TestReclaimStepRefusesWhatItCannotPlace(t *testing.T) {
	for _, c := range []struct {
		logical StepNumber
		index   int
	}{{DockerReclaimLogicalLimit, 0}, {0, DockerReclaimPerTarget}, {0, -1}} {
		if step, ok := DockerReclaimStep(c.logical, c.index); ok {
			t.Fatalf("%+v placed at %d", c, step)
		}
	}
	if _, _, ok := ParseDockerReclaimStep(DockerReclaimStepLimit); ok {
		t.Fatal("the limit decoded")
	}
}
