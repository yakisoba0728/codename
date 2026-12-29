package cli

import (
	"maps"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/compose"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func (c *composeInput) problem(path string, rule compose.Rule) {
	c.problems = append(c.problems, compose.Problem{Path: path, Rule: rule, Code: errcode.REQ006, Severity: compose.SeverityError})
}

func (c *composeInput) warning(path string, rule compose.Rule) {
	c.problems = append(c.problems, compose.Problem{Path: path, Rule: rule, Code: errcode.REQ006, Severity: compose.SeverityWarning})
}

func (c *composeInput) report() map[string]any {
	var services []map[string]any
	if c.project != nil {
		for _, service := range c.project.Services {
			services = append(services, map[string]any{"service": service.Name, "application": c.name + "-" + service.Name,
				"pinned": service.Image.Pinned(), "expose": service.Expose, "volumes": len(service.Mounts), "http": c.http[service.Name]})
		}
	}
	return map[string]any{"valid": c.project != nil, "deployable": !c.problems.HasErrors(), "services": services, "problems": c.problems}
}

func (c *composeInput) review() {
	if !resourceName.MatchString(c.name) {
		c.problem("/name", "compose.application-name")
	}
	if len(c.project.Services) > 50 {
		c.problem("/services", "compose.application-limit")
	}
	if !commonStackNetwork(c.project) {
		c.problem("/networks", "compose.single-network")
	}
	used := make(map[string]bool)
	claims := make(map[client.UID]bool)
	plain := make(map[string]bool)
	secrets := make(map[string]bool)
	for i := range c.project.Services {
		svc := &c.project.Services[i]
		used[svc.Name] = true
		path := "/services/" + svc.Name
		c.reviewService(svc, path)
		c.reviewMounts(svc, path, claims)
		c.reviewEnvironment(svc, path, plain, secrets)
	}
	if unused(used, c.digests) || unused(used, c.http) || unused(used, c.health) || unused(used, c.generations) {
		c.problem("/services", "compose.unknown-service-option")
	}
	if len(claims) != len(c.claims) {
		c.problem("/volumes", "compose.unused-claim")
	}
	if unused(plain, c.public) {
		c.problem("/public-env", "compose.unused-variable")
	}
	for _, id := range c.secrets {
		if !secrets[id.String()] {
			c.problem("/secret-ref", "compose.unused-secret")
			break
		}
	}
}

func unused[T any](used map[string]bool, values map[string]T) bool {
	return slices.ContainsFunc(slices.Collect(maps.Keys(values)), func(name string) bool { return !used[name] })
}

// Every service shares one application-private bridge on the pinned server.
// Never flatten two intentionally separate networks.
func commonStackNetwork(project *compose.Project) bool {
	var common string
	for _, svc := range project.Services {
		name := "default"
		if len(svc.Networks) > 1 {
			return false
		}
		if len(svc.Networks) == 1 {
			name = svc.Networks[0]
		}
		if common != "" && name != common {
			return false
		}
		common = name
	}
	return len(project.Networks) <= 1 && (len(project.Networks) == 0 || project.Networks[0] == common)
}

func (c *composeInput) reviewService(svc *compose.Service, path string) {
	if !resourceName.MatchString(c.name + "-" + svc.Name) {
		c.problem(path, "compose.application-name")
	}
	if pin := c.digests[svc.Name]; pin != "" {
		if svc.Image.Pinned() && svc.Image.Digest != pin {
			c.problem(path+"/image", "compose.pin-mismatch")
		}
		svc.Image.Digest = pin
	}
	if !svc.Image.Pinned() {
		c.problem(path+"/image", "compose.digest-required")
	}
	if len(svc.Expose) != 1 {
		c.problem(path+"/expose", "compose.single-tcp-port")
	}
	if svc.Command != nil {
		c.problem(path+"/command", "compose.image-command")
	}
	if svc.Entrypoint != nil {
		c.problem(path+"/entrypoint", "compose.image-entrypoint")
	}
	if svc.Restart != "" && svc.Restart != "no" {
		c.problem(path+"/restart", "compose.restart-policy")
	}
	if len(svc.DependsOn) != 0 {
		c.problem(path+"/depends_on", "compose.start-order")
	}
	if len(svc.Labels) != 0 {
		c.problem(path+"/labels", "compose.container-labels")
	}
	if c.health[svc.Name] != "" {
		c.http[svc.Name] = true
	}
	if svc.Healthcheck != nil {
		if c.health[svc.Name] == "" {
			c.problem(path+"/healthcheck", "compose.http-probe-required")
		} else {
			c.warning(path+"/healthcheck", "compose.replaced-with-http-probe")
		}
	}
	if !composeLimits(*svc).Valid(nil) || svc.Limits.NanoCPUs%1_000_000 != 0 {
		c.problem(path+"/deploy/resources/limits", "compose.resource-range")
	}
}

func composeLimits(svc compose.Service) work.DockerStack {
	return work.DockerStack{Project: "c", Service: "s", CPUMillis: uint64(max(int64(0), svc.Limits.NanoCPUs) / 1_000_000), MemoryBytes: uint64(max(int64(0), svc.Limits.MemoryBytes))}
}

func (c *composeInput) reviewMounts(svc *compose.Service, path string, claimed map[client.UID]bool) {
	if len(svc.Mounts) > 16 {
		c.problem(path+"/volumes", "compose.mount-limit")
	}
	for _, mount := range svc.Mounts {
		id, ok := c.claims[mount.Volume]
		switch {
		case !ok:
			c.problem(path+"/volumes", "compose.claim-required")
		case claimed[id]:
			c.problem(path+"/volumes", "compose.single-writer")
		case mount.ReadOnly:
			c.problem(path+"/volumes", "compose.writable-claim")
		default:
			claimed[id] = true
		}
	}
}

func (c *composeInput) reviewEnvironment(svc *compose.Service, path string, plain, usedSecrets map[string]bool) {
	base := path + "/environment"
	stack := composeLimits(*svc)
	stack.Project, stack.Service = c.name, svc.Name
	var refs []work.RuntimeSecret
	for _, entry := range svc.Environment {
		if entry.SecretRef == "" {
			plain[entry.Name] = true
			switch {
			case !work.ValidPublicVariable(entry.Name, entry.Value):
				c.problem(base, "compose.use-secret-ref")
			case !c.public[entry.Name]:
				c.problem(base, "compose.public-env-required")
			default:
				stack.Environment = append(stack.Environment, work.PublicVariable{Key: entry.Name, Value: entry.Value})
			}
			continue
		}
		usedSecrets[entry.SecretRef] = true
		id, err := work.ParseID(entry.SecretRef)
		if err != nil || !work.ValidRuntimeSecretKey(entry.Name) || strings.HasPrefix(entry.Name, "CODENAME_") {
			c.problem(base, "compose.secret-key")
		}
		// Only the ID is available during local review. The release captures
		// the active version and validates it again before secret delivery.
		refs = append(refs, work.RuntimeSecret{Key: entry.Name, Version: id})
	}
	if len(refs) > 0 && len(svc.Mounts) > 0 {
		c.problem(base, "compose.single-writer-secret")
	}
	if !work.ValidRuntimeSecrets(refs) || !stack.Valid(refs) {
		c.problem(base, "compose.workload-profile")
	}
}
