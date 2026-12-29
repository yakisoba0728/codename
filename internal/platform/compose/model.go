package compose

import "time"

// Project is the normalized allowlisted subset of one Compose file. It holds
// no secret values: a secret is present only as its SecretRef.
type Project struct {
	Name          string         `json:"name,omitempty"`
	Services      []Service      `json:"services"`
	Volumes       []string       `json:"volumes,omitempty"`
	Networks      []string       `json:"networks,omitempty"`
	Substitutions []Substitution `json:"substitutions,omitempty"`
}

// Service is one normalized service. Command and Entrypoint keep the
// difference between an omitted value (nil, image default) and an explicit
// empty list. Environment holds the inline entries in document order until
// CheckFiles merges the env_file entries and sorts the result by name.
type Service struct {
	Name        string            `json:"name"`
	Image       Image             `json:"image"`
	Command     []string          `json:"command"`
	Entrypoint  []string          `json:"entrypoint"`
	Environment []EnvVar          `json:"environment,omitempty"`
	EnvFiles    []FileRef         `json:"envFiles,omitempty"`
	Expose      []uint16          `json:"expose,omitempty"`
	Mounts      []Mount           `json:"mounts,omitempty"`
	Networks    []string          `json:"networks,omitempty"`
	Healthcheck *Healthcheck      `json:"healthcheck,omitempty"`
	Restart     string            `json:"restart,omitempty"`
	DependsOn   []Dependency      `json:"dependsOn,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Limits      Limits            `json:"limits"`
}

// Image is a registry-qualified reference. A tag-only image is resolved to a
// digest by the planner before apply.
type Image struct {
	Name   string `json:"name"`
	Tag    string `json:"tag,omitempty"`
	Digest string `json:"digest,omitempty"`
}

// Pinned reports whether the image already names its digest.
func (i Image) Pinned() bool { return i.Digest != "" }

// EnvVar is one container environment entry. A secret entry has SecretRef and
// no Value. Shadowed lists the sources it overrode.
type EnvVar struct {
	Name      string   `json:"name"`
	Value     string   `json:"value,omitempty"`
	SecretRef string   `json:"secretRef,omitempty"`
	Source    Source   `json:"source"`
	File      string   `json:"file,omitempty"`
	Shadowed  []Source `json:"shadowed,omitempty"`
}

// FileRef is a file the project reads, by its cleaned path under the source
// root and the pointer of the field that named it.
type FileRef struct {
	Path    string `json:"path"`
	Pointer string `json:"pointer"`
}

// Mount attaches a stack-owned named volume.
type Mount struct {
	Volume   string `json:"volume"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// Healthcheck is a container-scoped probe. Test is nil when the image's own
// healthcheck applies.
type Healthcheck struct {
	Disable       bool          `json:"disable,omitempty"`
	Test          []string      `json:"test,omitempty"`
	Interval      time.Duration `json:"interval,omitempty"`
	Timeout       time.Duration `json:"timeout,omitempty"`
	StartPeriod   time.Duration `json:"startPeriod,omitempty"`
	StartInterval time.Duration `json:"startInterval,omitempty"`
	Retries       int           `json:"retries,omitempty"`
}

// Dependency is a start-order edge with its readiness condition.
type Dependency struct {
	Service   string `json:"service"`
	Condition string `json:"condition"`
}

// Limits are the resource ceilings from deploy.resources.limits. Zero means unset.
type Limits struct {
	NanoCPUs    int64 `json:"nanoCpus,omitempty"`
	MemoryBytes int64 `json:"memoryBytes,omitempty"`
}

// Substitution shows how one field changed during interpolation. A field that
// read a secret has Redacted set and no Rendered value.
type Substitution struct {
	Path      string      `json:"path"`
	Original  string      `json:"original"`
	Rendered  string      `json:"rendered,omitempty"`
	Redacted  bool        `json:"redacted,omitempty"`
	Variables []Reference `json:"variables"`
}
