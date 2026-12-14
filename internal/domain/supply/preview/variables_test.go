package preview_test

import (
	"errors"
	"slices"
	"testing"
	"testing/quick"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
)

func TestMissingRequired(t *testing.T) {
	for _, tc := range []struct {
		name               string
		required, expected []string
		want               []string
	}{
		{"all available", []string{"A", "B"}, []string{"B", "A", "C"}, []string{}},
		{"none available", []string{"B", "A"}, nil, []string{"A", "B"}},
		{"sorted and deduplicated", []string{"C", "A", "C", "B", "A"}, []string{"B"}, []string{"A", "C"}},
		{"no requirement", nil, []string{"A"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := preview.MissingRequired(tc.required, tc.expected); !slices.Equal(got, tc.want) {
				t.Fatalf("MissingRequired() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMissingRequiredProperty(t *testing.T) {
	property := func(required, available []string) bool {
		got := preview.MissingRequired(required, available)
		return slices.IsSorted(got) && len(slices.Compact(slices.Clone(got))) == len(got) &&
			!slices.ContainsFunc(got, func(key string) bool {
				return !slices.Contains(required, key) || slices.Contains(available, key)
			}) &&
			!slices.ContainsFunc(required, func(key string) bool {
				return !slices.Contains(available, key) && !slices.Contains(got, key)
			})
	}
	if err := quick.Check(property, nil); err != nil {
		t.Fatal(err)
	}
}

func TestValidVariablesEnvironment(t *testing.T) {
	application := preview.Placement[int]{Project: 1, Environment: 10, Name: "production"}
	for _, tc := range []struct {
		name      string
		variables preview.Placement[int]
		ok        bool
	}{
		{"dedicated environment", preview.Placement[int]{Project: 1, Environment: 11, Name: "preview-variables"}, true},
		{"the application's own environment", preview.Placement[int]{Project: 1, Environment: 10, Name: "production"}, false},
		{"another project", preview.Placement[int]{Project: 2, Environment: 11, Name: "preview-variables"}, false},
		{"generated environment", preview.Placement[int]{Project: 1, Environment: 11, Name: "preview-pr-7"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := preview.ValidVariablesEnvironment(application, tc.variables)
			if tc.ok != (err == nil) || err != nil && !errors.Is(err, preview.ErrVariablesEnvironment) {
				t.Fatalf("ValidVariablesEnvironment() = %v, want ok=%t", err, tc.ok)
			}
		})
	}
}
