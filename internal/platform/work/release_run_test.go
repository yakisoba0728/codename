package work

import "testing"

func TestReleaseRunIDIsDeterministicPerLedgerPosition(t *testing.T) {
	org, app, revision := ID{1}, ID{2}, ID{3}
	first := ReleaseRunID(org, app, revision, 1)
	if first != ReleaseRunID(org, app, revision, 1) {
		t.Fatal("the same ledger position derived different run IDs")
	}
	if _, err := ParseID(first.String()); err != nil {
		t.Fatalf("run ID %s is not a canonical UUID: %v", first, err)
	}
	for name, other := range map[string]ID{
		"next run":          ReleaseRunID(org, app, revision, 2),
		"other revision":    ReleaseRunID(org, app, ID{4}, 1),
		"other application": ReleaseRunID(org, ID{4}, revision, 1),
		"other org":         ReleaseRunID(ID{4}, app, revision, 1),
		"build artifact":    BuildArtifactID(org, app, revision),
	} {
		if other == first {
			t.Errorf("%s shares the run ID %s", name, first)
		}
	}
}
