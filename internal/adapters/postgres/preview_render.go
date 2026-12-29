package postgres

import (
	"encoding/json"
	"strings"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type previewWebTemplate struct {
	Type         string          `json:"type"`
	Availability string          `json:"availability"`
	Ports        json.RawMessage `json:"ports"`
	Probes       json.RawMessage `json:"probes,omitempty"`
	Resources    json.RawMessage `json:"resources,omitempty"`
}

type previewWebService struct {
	previewWebTemplate
	Env            map[string]map[string]work.ID `json:"env,omitempty"`
	SecretDelivery map[string]string             `json:"secretDelivery,omitempty"`
}

// Render only the allowlisted parts of a web template. A new optional field
// in the application schema must not implicitly cross this boundary.
func (p *previewCandidate) render() (plans.SpecificationDocument, error) {
	var app specApplication
	var raw struct {
		Source struct {
			Git struct {
				URL       string  `json:"url"`
				Ref       string  `json:"ref"`
				Context   string  `json:"context,omitempty"`
				SourceRef work.ID `json:"sourceRef"`
			} `json:"git"`
		}
		Build struct {
			Strategy    string  `json:"strategy"`
			Dockerfile  string  `json:"dockerfile,omitempty"`
			Target      string  `json:"target,omitempty"`
			RegistryRef work.ID `json:"registryRef"`
		}
		Services map[string]previewWebTemplate
	}
	settings := previewSettings{SourceRef: p.source.Bytes, PlacementGroupRef: p.placement.Bytes}
	if json.Unmarshal(p.spec, &app) != nil || !settings.accepts(app) || json.Unmarshal(p.spec, &raw) != nil ||
		raw.Build.RegistryRef != p.registry.Bytes || !validate.SameGitBranch(raw.Source.Git.Ref, p.base) ||
		!validate.ApprovedGitBranch(p.base) {
		return plans.SpecificationDocument{}, errcode.REQ006
	}
	placement := app.Placements[0]
	service := previewWebService{
		previewWebTemplate: raw.Services[placement.Service],
		Env:                make(map[string]map[string]work.ID, len(p.bindings)),
		SecretDelivery:     make(map[string]string, len(p.bindings)),
	}
	for _, ref := range p.bindings {
		service.Env[ref.Key] = map[string]work.ID{"secretRef": ref.Binding.SecretID}
		service.SecretDelivery[ref.Key] = "file"
	}
	spec, err := json.Marshal(map[string]any{
		"source": raw.Source, "build": raw.Build, "services": map[string]previewWebService{placement.Service: service},
		"placements": []any{map[string]any{"name": placement.Name, "service": placement.Service, "groupRef": work.ID(p.placement.Bytes), "replicas": 1}},
	})
	if err != nil {
		return plans.SpecificationDocument{}, err
	}
	return plans.SpecificationDocument{Kind: "Application", Name: p.name, Spec: spec, Git: &ports.SpecGitBinding{
		SourceID: p.source.Bytes, RegistryID: p.registry.Bytes, Branch: strings.TrimPrefix(p.base, "refs/heads/"),
	}}, nil
}
