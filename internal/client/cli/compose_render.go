package cli

import (
	"encoding/json"
	"strconv"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/compose"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func (c *composeInput) plan(group, server client.UID) (client.SpecPlan, error) {
	var plan client.SpecPlan
	for _, svc := range c.project.Services {
		spec, err := c.render(svc, group, server)
		if err != nil {
			return plan, err
		}
		name := c.name + "-" + svc.Name
		if err := addApplicationDocument(&plan, name, c.generations[svc.Name], spec); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

func (c *composeInput) render(svc compose.Service, group, server client.UID) (client.ApplicationSpec, error) {
	image := svc.Image.Name
	if svc.Image.Tag != "" {
		image += ":" + svc.Image.Tag
	}
	image += "@sha256:" + svc.Image.Digest
	ports := []client.ServicePort{{Name: "tcp", Protocol: "tcp", Port: int(svc.Expose[0])}}
	service := client.ApplicationService{Availability: "replicated", Type: "worker", Ports: &ports, Image: &image}
	if c.http[svc.Name] {
		service.Type = "web"
		ports[0].Name, ports[0].Protocol = "http", "http"
	}
	if probe := c.health[svc.Name]; probe != "" {
		service.Probes = &client.ServiceProbes{Readiness: &client.Probe{HttpGet: &client.ProbeHTTP{Path: probe}, Interval: 10, Timeout: 3}}
	}
	if len(svc.Mounts) > 0 {
		service.Availability = "stateful"
		mounts := make([]client.VolumeMount, 0, len(svc.Mounts))
		for _, m := range svc.Mounts {
			mounts = append(mounts, client.VolumeMount{ClaimRef: c.claims[m.Volume], MountPath: m.Target})
		}
		service.Volumes = &mounts
	}
	if err := c.renderEnvironment(svc, &service); err != nil {
		return client.ApplicationSpec{}, err
	}
	service.Resources = stackResources(svc)
	return client.ApplicationSpec{
		Source:     &client.AppSource{Image: &image},
		Placements: []client.Placement{{Name: "primary", Service: svc.Name, Replicas: 1, GroupRef: group, Scheduling: &client.Scheduling{ServerRef: &server}}},
		Services:   map[string]client.ApplicationService{svc.Name: service},
	}, nil
}

func stackResources(svc compose.Service) *client.ServiceResources {
	settings := composeLimits(svc)
	if settings.CPUMillis == 0 && settings.MemoryBytes == 0 {
		return nil
	}
	limits := &client.ResourceQuantity{}
	if settings.CPUMillis > 0 {
		limits.Cpu = new(strconv.FormatUint(settings.CPUMillis, 10) + "m")
	}
	if settings.MemoryBytes > 0 {
		limits.Memory = new(strconv.FormatUint(settings.MemoryBytes, 10))
	}
	return &client.ServiceResources{Limits: limits}
}

func (c *composeInput) renderEnvironment(svc compose.Service, service *client.ApplicationService) error {
	var project client.EnvValue
	if err := project.FromEnvValue0(c.name); err != nil {
		return invalidOption("name")
	}
	env := map[string]client.EnvValue{work.ComposeProjectKey: project}
	deliveries := make(map[string]client.ApplicationServiceSecretDelivery)
	for _, entry := range svc.Environment {
		var value client.EnvValue
		if entry.SecretRef != "" {
			id, err := requiredID(entry.SecretRef, "--secret-ref")
			if err != nil || value.FromEnvSecretRef(client.EnvSecretRef{SecretRef: id}) != nil {
				return invalidOption("secret-ref")
			}
			deliveries[entry.Name] = "file"
		} else if value.FromEnvValue0(entry.Value) != nil {
			return invalidOption("public-env")
		}
		env[entry.Name] = value
	}
	service.Env = &env
	if len(deliveries) != 0 {
		service.SecretDelivery = &deliveries
	}
	return nil
}

func storedComposeImage(app *client.Application) (string, error) {
	spec := app.Spec
	bad := issue(errcode.REQ006, "invalid", "compose")
	if len(spec.Services) != 1 || len(spec.Placements) != 1 || spec.Source == nil || spec.Source.Image == nil || spec.Source.Git != nil ||
		spec.Build != nil || spec.Release != nil || spec.Extensions != nil {
		return "", bad
	}
	p := spec.Placements[0]
	svc, ok := spec.Services[p.Service]
	if !ok || p.Replicas != 1 || p.Scheduling == nil || p.Scheduling.ServerRef == nil || !nonzeroID(*p.Scheduling.ServerRef) ||
		svc.Image == nil || *svc.Image != *spec.Source.Image || svc.Ports == nil || len(*svc.Ports) != 1 {
		return "", bad
	}
	raw, err := json.Marshal(svc)
	if err != nil {
		return "", bad
	}
	stack, valid := work.DockerStackSpec(app.Metadata.Name, p.Service, raw)
	if !valid || !stack.Networked() {
		return "", bad
	}
	return *svc.Image, nil
}
