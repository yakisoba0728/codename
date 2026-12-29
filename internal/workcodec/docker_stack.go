package workcodec

import (
	"slices"
	"strings"

	agentv1 "github.com/codename-dev/codename/internal/gen/agent/v1"
	"github.com/codename-dev/codename/internal/platform/work"
)

func setDockerStack(revision *DockerRevision, input DockerRevisionInput) error {
	stack := input.Stack
	if !stack.Valid(input.Secrets) || input.Slot != 1 || input.Placement == (work.ID{}) || len(input.Secrets) != 0 && len(input.Volumes) != 0 {
		return ErrNonCanonical
	}
	revision.EnvironmentNetwork = &DockerEnvironmentNetwork{Alias: stack.Service}
	settings := revision.Settings
	settings.CpuLimitMillis, settings.MemoryLimitBytes = stack.CPUMillis, stack.MemoryBytes
	settings.Environment = []*agentv1.EnvironmentEntry{{Key: work.ComposeProjectKey, Value: stack.Project}}
	for _, entry := range stack.Environment {
		settings.Environment = append(settings.Environment, &agentv1.EnvironmentEntry{Key: entry.Key, Value: entry.Value})
	}
	return nil
}

// ReadDockerStack requires the complete signed profile. A bare alias, plain
// variable, or resource ceiling cannot opt an ordinary app into a network.
func ReadDockerStack(revision *DockerRevision) (work.DockerStack, error) {
	settings := revision.GetSettings()
	network := revision.GetEnvironmentNetwork()
	var stack work.DockerStack
	if network == nil {
		if len(settings.GetEnvironment()) != 0 || settings.GetCpuLimitMillis() != 0 || settings.GetMemoryLimitBytes() != 0 {
			return stack, ErrWorkDenied
		}
		return stack, nil
	}
	if revision.GetSlot() != 1 || revision.GetPlacementId() == "" || len(settings.GetEnvironment()) > 129 ||
		len(settings.GetTmpfsPaths()) != 0 || len(revision.GetSecrets()) != 0 && len(revision.GetVolumes()) != 0 {
		return stack, ErrWorkDenied
	}
	stack.Service = network.GetAlias()
	stack.CPUMillis, stack.MemoryBytes = settings.GetCpuLimitMillis(), settings.GetMemoryLimitBytes()
	seen := false
	for _, entry := range settings.GetEnvironment() {
		if entry.GetKey() == work.ComposeProjectKey {
			if seen {
				return work.DockerStack{}, ErrWorkDenied
			}
			seen = true
			stack.Project = entry.GetValue()
			continue
		}
		stack.Environment = append(stack.Environment, work.PublicVariable{Key: entry.GetKey(), Value: entry.GetValue()})
	}
	slices.SortFunc(stack.Environment, func(a, b work.PublicVariable) int { return strings.Compare(a.Key, b.Key) })
	refs, err := DockerRuntimeSecrets(revision)
	if err != nil || !seen || network.GetAlias() == "" || !stack.Valid(refs) {
		return work.DockerStack{}, ErrWorkDenied
	}
	return stack, nil
}
