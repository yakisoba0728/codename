// Package templatecatalog verifies the CLI's immutable development examples.
// A fixture signature exercises the format. Only the compiled content pin
// authorizes bytes, and neither one confers an official release identity.
package templatecatalog

import (
	"embed"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	PostgreSQL = "postgresql"
	Umami      = "umami"
	UptimeKuma = "uptime-kuma"
	Source     = "bundled-development"

	// Only this workload compatibility version is in the development matrix.
	workloadVersion = "0.2.0"
	templateVersion = "1.0.0"
)

//go:embed catalog/*.json catalog/index.sig
var bundled embed.FS

var (
	ErrCatalog = errors.New("invalid or expired development template catalog")
	ErrPin     = errors.New("unknown, revoked or unpinned development template")
)

type Catalog struct {
	Source       string     `json:"source"`
	Official     bool       `json:"official"`
	IndexVersion uint64     `json:"indexVersion"`
	IndexDigest  string     `json:"indexDigest"`
	IssuedAt     time.Time  `json:"issuedAt"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	Templates    []Template `json:"templates"`
}

type Template struct {
	Name       string       `json:"name"`
	Version    string       `json:"version"`
	Digest     string       `json:"digest"`
	Title      string       `json:"title"`
	Tags       []string     `json:"tags"`
	MinVersion string       `json:"minVersion"`
	Requires   Requirements `json:"requires"`
	Parameters []Parameter  `json:"parameters"`
	Resource
	Notes   string `json:"notes"`
	Revoked bool   `json:"revoked"`
}

type Resource struct {
	Kind           string `json:"kind"`
	EngineVersion  string `json:"engineVersion,omitempty"`
	Port           int    `json:"port"`
	ReadinessPath  string `json:"readinessPath,omitempty"`
	VolumePath     string `json:"volumePath,omitempty"`
	Image          string `json:"image"`
	PlatformDigest string `json:"platformDigest"`
}

type Requirements struct {
	Runtime      string   `json:"runtime"`
	OS           string   `json:"os"`
	Arch         []string `json:"arch"`
	Topology     string   `json:"topology"`
	MinResources Minimum  `json:"minResources"`
	Capabilities []string `json:"capabilities"`
}

type Minimum struct {
	CPUs        int   `json:"cpus"`
	MemoryBytes int64 `json:"memoryBytes"`
	VolumeBytes int64 `json:"volumeBytes"`
}

type Parameter struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// Read always checks the embedded snapshot again, including at apply time.
// There are no network fetches, external trust roots or user-supplied paths.
func Read(now time.Time) (Catalog, error) {
	return read(bundled, now, development)
}

func (c Catalog) Lookup(name string) (Template, error) {
	for _, t := range c.Templates {
		if t.Name == name {
			return t, nil
		}
	}
	return Template{}, ErrPin
}

func (c Catalog) Select(name, version, digest string) (Template, error) {
	t, err := c.Lookup(name)
	if err != nil || t.Revoked || t.Version != version || t.Digest != digest {
		return Template{}, ErrPin
	}
	return t, nil
}

// AcceptsImage permits the exact signed upstream image or an untagged
// canonical registry mirror of its index. The registry's usual trust and
// pull checks still apply to the selected repository.
func (t Template) AcceptsImage(image string) bool {
	if t.Name == PostgreSQL {
		release, ok := managedpg.Lookup(t.EngineVersion)
		return ok && release.Image == t.Image && release.AcceptsImage(image)
	}
	if image == t.Image {
		return true
	}
	_, pin, pinned := strings.Cut(t.Image, "@")
	repo, ok := strings.CutSuffix(image, "@"+pin)
	ref, err := validate.RegistryImage(repo)
	return pinned && ok && err == nil && validate.OCIRepository(repo) &&
		strings.TrimPrefix(ref.Origin, "https://")+"/"+ref.Repository == repo
}

// Matches checks facts from an authenticated report. Capacity is the engine's
// total, not free memory or a reservation. The claim is checked independently.
func (t Template) Matches(target work.TemplateTarget) bool {
	r, engine := t.Requires, target.Engine
	if target.Product != t.MinVersion || engine.OS != r.OS || !slices.Contains(r.Arch, engine.Architecture) ||
		engine.CPUs < r.MinResources.CPUs || engine.MemoryBytes < r.MinResources.MemoryBytes {
		return false
	}
	for _, capability := range r.Capabilities {
		if !slices.Contains(target.Capabilities, capability) {
			return false
		}
	}
	return true
}
