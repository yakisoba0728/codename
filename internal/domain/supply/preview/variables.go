package preview

import (
	"errors"
	"slices"
	"strings"
)

// ErrVariablesEnvironment marks a preview group whose variables environment
// could leak production values into previews (rulings/pr-previews-v04.md §8).
var ErrVariablesEnvironment = errors.New("preview variables environment rejected")

// Placement names the project, environment and environment name a resolver read
// for one side of the preview variables rule.
type Placement[ID comparable] struct {
	Project, Environment ID
	Name                 string
}

// ValidVariablesEnvironment accepts a variables environment only when it lives
// in the template application's project and is neither that application's own
// environment nor a generated per-pull-request environment.
func ValidVariablesEnvironment[ID comparable](application, variables Placement[ID]) error {
	if variables.Project != application.Project || variables.Environment == application.Environment ||
		strings.HasPrefix(variables.Name, EnvironmentPrefix) {
		return ErrVariablesEnvironment
	}
	return nil
}

// MissingRequired returns the sorted, deduplicated required keys that are not
// available.
func MissingRequired(required, available []string) []string {
	missing := []string{}
	for _, key := range required {
		if !slices.Contains(available, key) {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}
