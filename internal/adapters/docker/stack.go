package docker

import (
	"math"
	"slices"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func configureStack(stack work.DockerStack, netID string, options *client.ContainerCreateOptions) error {
	if stack.Empty() {
		return nil
	}
	if !stack.Valid(nil) || stack.CPUMillis > math.MaxInt64/1_000_000 || stack.MemoryBytes > math.MaxInt64 {
		return policy()
	}
	options.HostConfig.NanoCPUs = int64(stack.CPUMillis) * 1_000_000
	options.HostConfig.Memory = int64(stack.MemoryBytes)
	if stack.Networked() {
		options.NetworkingConfig.EndpointsConfig[netID].Aliases = []string{stack.Service}
	}
	for _, entry := range stack.Environment {
		options.Config.Env = append(options.Config.Env, entry.Key+"="+entry.Value)
	}
	return nil
}

func matchesStack(item container.InspectResponse, stack work.DockerStack) bool {
	if item.Config.Labels[stackLabel] != stack.Project || item.Config.Labels[aliasLabel] != stack.Service {
		return false
	}
	if stack.Empty() {
		return true
	}
	if item.HostConfig == nil || item.HostConfig.NanoCPUs < 0 || item.HostConfig.Memory < 0 ||
		uint64(item.HostConfig.NanoCPUs) != stack.CPUMillis*1_000_000 || uint64(item.HostConfig.Memory) != stack.MemoryBytes {
		return false
	}
	for _, entry := range stack.Environment {
		if !slices.Contains(item.Config.Env, entry.Key+"="+entry.Value) {
			return false
		}
	}
	return true
}

// Retirement and observation are based on the owned instance, which may
// have been created by a previous revision of the application.
func recoverStackNetwork(spec *runtime.DockerPlacement, labels map[string]string) bool {
	if db := labels[dbApplicationLabel]; db != "" {
		if !work.ValidDatabaseApplication(db) || labels[stackLabel] != "" || labels[aliasLabel] != "" {
			return false
		}
		spec.Stack = work.DockerStack{Database: db}
		return true
	}
	stack := work.DockerStack{Project: labels[stackLabel], Service: labels[aliasLabel]}
	if !stack.Valid(nil) {
		return false
	}
	spec.Stack = stack
	return true
}
