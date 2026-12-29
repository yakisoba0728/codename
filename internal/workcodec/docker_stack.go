package workcodec

import (
	"slices"
	"strings"

	agentv1 "github.com/codename-dev/codename/internal/gen/agent/v1"
	"github.com/codename-dev/codename/internal/platform/work"
)

func setDockerStack(revision *DockerRevision, input DockerRevisionInput) error {
	stack := input.Stack
	if !stack.ValidRuntime(input.Secrets) || input.Slot == 0 || (stack.Networked() || stack.Database != "") && input.Slot != 1 || input.Placement == (work.ID{}) || len(input.Secrets) != 0 && len(input.Volumes) != 0 {
		return ErrNonCanonical
	}
	settings := revision.Settings
	settings.CpuLimitMillis, settings.MemoryLimitBytes = stack.CPUMillis, stack.MemoryBytes
	if stack.Networked() {
		revision.EnvironmentNetwork = &DockerEnvironmentNetwork{Alias: stack.Service}
		settings.Environment = []*agentv1.EnvironmentEntry{{Key: work.ComposeProjectKey, Value: stack.Project}}
	}
	if stack.Database != "" {
		settings.Environment = []*agentv1.EnvironmentEntry{{Key: work.DatabaseApplicationKey, Value: stack.Database}}
	}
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
	if !hasDockerSettings(revision) {
		return stack, nil
	}
	if revision.GetSlot() == 0 || network != nil && (revision.GetSlot() != 1 || network.GetAlias() == "") ||
		revision.GetPlacementId() == "" || len(settings.GetEnvironment()) > 129 ||
		len(settings.GetTmpfsPaths()) != 0 || len(revision.GetSecrets()) != 0 && len(revision.GetVolumes()) != 0 {
		return stack, ErrWorkDenied
	}
	stack.Service = network.GetAlias()
	stack.CPUMillis, stack.MemoryBytes = settings.GetCpuLimitMillis(), settings.GetMemoryLimitBytes()
	seen := false
	for _, entry := range settings.GetEnvironment() {
		if entry.GetKey() == work.DatabaseApplicationKey {
			if stack.Database != "" || revision.GetSlot() != 1 || !work.ValidDatabaseApplication(entry.GetValue()) {
				return work.DockerStack{}, ErrWorkDenied
			}
			stack.Database = entry.GetValue()
			continue
		}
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
	if err != nil || seen != (network != nil) || !stack.ValidRuntime(refs) {
		return work.DockerStack{}, ErrWorkDenied
	}
	return stack, nil
}

func hasDockerSettings(revision *DockerRevision) bool {
	s := revision.GetSettings()
	return revision.GetEnvironmentNetwork() != nil || len(s.GetEnvironment()) != 0 || s.GetCpuLimitMillis() != 0 || s.GetMemoryLimitBytes() != 0
}
