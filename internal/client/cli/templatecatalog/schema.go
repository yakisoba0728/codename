package templatecatalog

import (
	"encoding/json/v2"
	"slices"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

// This schema deliberately has no expressions, object substitutions, URLs
// to fetch, routes, labels, commands, scripts or secret values. A new profile
// requires a reviewed renderer and a new snapshot. Unknown members fail closed.
type document struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Name    string   `json:"name"`
		Version string   `json:"version"`
		Title   string   `json:"title"`
		Tags    []string `json:"tags"`
	} `json:"metadata"`
	Spec struct {
		MinVersion string       `json:"minVersion"`
		Requires   Requirements `json:"requires"`
		Parameters []Parameter  `json:"parameters"`
		Resources  []Resource   `json:"resources"`
		Notes      string       `json:"notes"`
	} `json:"spec"`
}

func (e entry) decode(data []byte) (Template, error) {
	var doc document
	if json.Unmarshal(data, &doc, json.RejectUnknownMembers(true)) != nil {
		return Template{}, ErrCatalog
	}
	meta, spec := doc.Metadata, doc.Spec
	if doc.APIVersion != "codename.example/v1alpha1" || doc.Kind != "Template" ||
		meta.Name != e.Name || meta.Version != e.Version || meta.Title == "" || len(meta.Tags) == 0 ||
		spec.MinVersion != workloadVersion || len(spec.Resources) != 1 {
		return Template{}, ErrCatalog
	}
	t := Template{Name: e.Name, Version: e.Version, Digest: e.Manifest.Digest, Title: meta.Title, Tags: meta.Tags,
		MinVersion: spec.MinVersion, Requires: spec.Requires, Parameters: spec.Parameters, Resource: spec.Resources[0], Notes: spec.Notes}
	if !t.valid() {
		return Template{}, ErrCatalog
	}
	return t, nil
}

func (t Template) valid() bool {
	image, err := validate.RegistryImage(t.Image)
	r := t.Requires
	if err != nil || image.Digest == "" || !validDigest(t.PlatformDigest) || r.Runtime != "docker" ||
		r.OS != "linux" || r.Topology != "single-server" || !slices.Equal(r.Arch, []string{"amd64"}) ||
		r.MinResources.CPUs < 1 || r.MinResources.MemoryBytes < 1<<30 {
		return false
	}
	claim := Parameter{Name: "volume-claim-id", Type: "string", Required: true}
	secret := func(name string) Parameter { return Parameter{Name: name, Type: "secretRef", Required: true} }
	caps := []string{work.DockerRevisionCapability}
	switch t.Name {
	case PostgreSQL:
		return t.Kind == managedpg.Kind && t.EngineVersion == "18" && t.AcceptsImage(t.Image) && t.Port == managedpg.Port &&
			t.VolumePath == managedpg.MountPath && r.MinResources.VolumeBytes >= 1<<30 && t.ReadinessPath == "" &&
			slices.Equal(t.Parameters, []Parameter{claim, secret("password-secret-id")}) &&
			slices.Equal(r.Capabilities, append(caps, "docker-volume-revisions", "docker-workload-tmpfs", "docker-postgresql-18"))
	case UptimeKuma:
		return t.Kind == "Application" && t.EngineVersion == "" && t.Port == 3001 && t.ReadinessPath == "/" &&
			image.Digest == work.UptimeKumaIndex && t.VolumePath == work.UptimeKumaMount && r.MinResources.VolumeBytes >= 1<<30 &&
			slices.Equal(t.Parameters, []Parameter{claim}) && slices.Equal(r.Capabilities, append(caps, "docker-volume-revisions"))
	case Umami:
		return t.Kind == "Application" && t.EngineVersion == "" && t.Port == 3000 && t.ReadinessPath == "/api/heartbeat" &&
			t.VolumePath == "" && r.MinResources.VolumeBytes == 0 && slices.Equal(r.Capabilities, caps) &&
			slices.Equal(t.Parameters, []Parameter{secret("database-url-secret-id"), secret("app-secret-id")})
	default:
		return false
	}
}
