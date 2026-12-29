package work

import (
	"encoding/json"
	"strconv"
	"strings"
)

// DockerStackSpec reads only the reviewed public settings. Both the worker
// and signer use the stored immutable revision, never the caller's YAML.
func DockerStackSpec(application, service string, raw json.RawMessage) (DockerStack, bool) {
	var spec struct {
		Env            map[string]json.RawMessage
		SecretDelivery map[string]string
		Resources      *struct {
			Requests json.RawMessage
			Limits   *struct{ CPU, Memory *string }
		}
	}
	if json.Unmarshal(raw, &spec) != nil {
		return DockerStack{}, false
	}
	project, hasStack := spec.Env[ComposeProjectKey]
	if !hasStack {
		if spec.Resources != nil {
			return DockerStack{}, false
		}
		for _, v := range spec.Env {
			if len(v) == 0 || v[0] != '{' {
				return DockerStack{}, false
			}
		}
		return DockerStack{}, true
	}
	stack := DockerStack{Service: service}
	if json.Unmarshal(project, &stack.Project) != nil || stack.ApplicationName() != application {
		return DockerStack{}, false
	}
	if resources := spec.Resources; resources != nil {
		if len(resources.Requests) != 0 || resources.Limits == nil {
			return DockerStack{}, false
		}
		if cpu := resources.Limits.CPU; cpu != nil {
			number, ok := strings.CutSuffix(*cpu, "m")
			value, err := strconv.ParseUint(number, 10, 64)
			if !ok || err != nil || value == 0 {
				return DockerStack{}, false
			}
			stack.CPUMillis = value
		}
		if memory := resources.Limits.Memory; memory != nil {
			value, err := strconv.ParseUint(*memory, 10, 64)
			if err != nil || value == 0 {
				return DockerStack{}, false
			}
			stack.MemoryBytes = value
		}
	}
	fields := make(map[string]string)
	for key, value := range spec.Env {
		if key == ComposeProjectKey {
			continue
		}
		if len(value) > 0 && value[0] == '{' {
			if !ValidRuntimeSecretKey(key) || spec.SecretDelivery[key] != "file" {
				return DockerStack{}, false
			}
			continue
		}
		var plain string
		if len(value) == 0 || value[0] != '"' || json.Unmarshal(value, &plain) != nil || spec.SecretDelivery[key] != "" {
			return DockerStack{}, false
		}
		fields[key] = plain
	}
	stack.Environment = SortedVariables(fields)
	return stack, stack.Valid(nil)
}
