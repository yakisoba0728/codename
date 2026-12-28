package releases

import (
	"slices"
	"testing"
	"time"
)

func TestSustainedReadinessRequiresFreshUnbrokenWindow(t *testing.T) {
	now := time.Unix(100, 0)
	rule := Readiness{Window: 10 * time.Second, MaxGap: 6 * time.Second, Fresh: 2 * time.Second}
	for _, tc := range []struct {
		name  string
		ages  []int
		ready bool
	}{
		{name: "exact window in arbitrary order", ages: []int{5, 10, 0}, ready: true},
		{name: "newest first with duplicate", ages: []int{0, 5, 5, 10}, ready: true},
		{name: "only newest interval counts", ages: []int{0, 5, 12, 17, 22}},
		{name: "too short", ages: []int{9, 5, 0}},
		{name: "too old", ages: []int{13, 8, 3}},
		{name: "too far in the future", ages: []int{7, 2, -3}},
		{name: "broken interval", ages: []int{12, 7, 0}},
		{name: "no reports"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reports []time.Time
			for _, age := range tc.ages {
				reports = append(reports, now.Add(-time.Duration(age)*time.Second))
			}
			original := slices.Clone(reports)
			if got := rule.Sustained(reports, now); got != tc.ready {
				t.Fatalf("Sustained = %t, want %t", got, tc.ready)
			}
			if !slices.Equal(reports, original) {
				t.Fatal("Sustained reordered the caller's reports")
			}
		})
	}
}

func TestRolloutLimitsEnforceEnvelopeBudget(t *testing.T) {
	if !((Limits{DefaultMinReady, DefaultDrainTimeout}).Valid(MaxDrainTimeout)) ||
		!((Limits{MaxMinReady, MaxDrainTimeout}).Valid(MaxDrainTimeout)) ||
		!((Limits{0, time.Second}).Valid(MaxDrainTimeout)) {
		t.Fatal("valid default or boundary limits denied")
	}
	for _, invalid := range []Limits{
		{-time.Second, time.Second}, {MaxMinReady + time.Second, time.Second},
		{DefaultMinReady, 0}, {DefaultMinReady, MaxDrainTimeout + time.Second},
	} {
		if invalid.Valid(MaxDrainTimeout) {
			t.Fatalf("accepted unsupported rollout limits: %+v", invalid)
		}
	}
}
