package work

import (
	"encoding/json"
	"strconv"
	"strings"
)

type dockerServiceSettings struct {
	Env            map[string]json.RawMessage
	SecretDelivery map[string]string
	Resources      *struct {
		Requests json.RawMessage
		Limits   *struct{ CPU, Memory *string }
	}
}

// DockerStackSpec reads only the reviewed public settings. Both the worker
// and signer use the stored immutable revision, never the caller's YAML.
// An ordinary application remains on its own network, even with settings.
func DockerStackSpec(application, service string, raw json.RawMessage) (DockerStack, bool) {
	var spec dockerServiceSettings
	if json.Unmarshal(raw, &spec) != nil || len(raw) == 0 || raw[0] != '{' {
		return DockerStack{}, false
	}
	var stack DockerStack
	if project, ok := spec.Env[ComposeProjectKey]; ok {
		stack.Service = service
		if json.Unmarshal(project, &stack.Project) != nil || stack.ApplicationName() != application {
			return DockerStack{}, false
		}
	}
	if rawID, ok := spec.Env[DatabaseApplicationKey]; ok {
		if json.Unmarshal(rawID, &stack.Database) != nil || !ValidDatabaseApplication(stack.Database) ||
			spec.SecretDelivery[DatabasePasswordKey] != "file" || len(spec.Env[DatabasePasswordKey]) == 0 || spec.Env[DatabasePasswordKey][0] != '{' {
			return DockerStack{}, false
		}
	}
	if !spec.readLimits(&stack) || !spec.readEnvironment(&stack) || !stack.Valid(nil) {
		return DockerStack{}, false
	}
	return stack, true
}

func (spec dockerServiceSettings) readLimits(stack *DockerStack) bool {
	resources := spec.Resources
	if resources == nil {
		return true
	}
	if len(resources.Requests) != 0 || resources.Limits == nil {
		return false
	}
	limits := resources.Limits
	if limits.CPU != nil {
		value, milli := strings.CutSuffix(*limits.CPU, "m")
		n, err := strconv.ParseUint(value, 10, 32)
		if err != nil || n == 0 {
			return false
		}
		if !milli {
			n *= 1000
		}
		stack.CPUMillis = n
	}
	if limits.Memory != nil {
		s := *limits.Memory
		multiplier := uint64(1)
		for i, unit := range []string{"Ki", "Mi", "Gi"} {
			if n, ok := strings.CutSuffix(s, unit); ok {
				s, multiplier = n, 1<<(10*(i+1))
				break
			}
		}
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil || n == 0 || n > (1<<50)/multiplier {
			return false
		}
		stack.MemoryBytes = n * multiplier
	}
	return limits.CPU != nil || limits.Memory != nil
}

func (spec dockerServiceSettings) readEnvironment(stack *DockerStack) bool {
	fields := make(map[string]string)
	for key, value := range spec.Env {
		if key == ComposeProjectKey || key == DatabaseApplicationKey {
			continue
		}
		if len(value) > 0 && value[0] == '{' {
			if !ValidRuntimeSecretKey(key) || (stack.Networked() || stack.Database != "") && spec.SecretDelivery[key] != "file" {
				return false
			}
			if _, collision := spec.Env[key+"_FILE"]; collision {
				return false
			}
			continue
		}
		var plain string
		if len(value) == 0 || value[0] != '"' || json.Unmarshal(value, &plain) != nil || spec.SecretDelivery[key] != "" {
			return false
		}
		fields[key] = plain
	}
	stack.Environment = SortedVariables(fields)
	return true
}
