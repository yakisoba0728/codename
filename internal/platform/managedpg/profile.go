// Package managedpg validates managed database declarations and renders them
// into the generic Application document that the deploy pipeline already runs.
package managedpg

import (
	_ "embed"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	Kind = "DataService"
	// PostgreSQL names the only engine, its rendered service and its port.
	PostgreSQL = "postgresql"
	Port       = 5432
	// MountPath is the image's declared volume; PostgreSQL 18 keeps PGDATA in a versioned subdirectory.
	MountPath   = "/var/lib/postgresql"
	PasswordEnv = work.DatabasePasswordKey
	// Role is the image's default login role and database. Signed Docker work
	// carries no plain environment entries, so the rendering keeps the defaults.
	Role = "postgres"

	readWriteOnce = "ReadWriteOnce"
	// MaxName keeps PasswordKey within the 64-character secret key limit.
	MaxName = 64 - len("PG__PASSWORD")
)

var (
	ErrRelease  = errors.New("data service release is not in the catalog")
	ErrVolume   = errors.New("data service volume is not a pinned single-writer claim")
	ErrPassword = errors.New("data service password reference is missing")
)

// Release is one supported major version and its digest-pinned image.
type Release struct {
	Version string `json:"version"`
	Image   string `json:"image"`
}

// The console and the Go renderer share this image pin. Updating the catalog
// changes both declarations together.
//
//go:embed postgres18.txt
var postgres18 string

var catalog = []Release{{
	Version: "18",
	Image:   strings.TrimSpace(postgres18),
}}

func Catalog() []Release { return slices.Clone(catalog) }

func Lookup(version string) (Release, bool) {
	index := slices.IndexFunc(catalog, func(release Release) bool { return release.Version == version })
	if index < 0 {
		return Release{}, false
	}
	return catalog[index], true
}

type Spec struct {
	Engine          string   `json:"engine"`
	Version         string   `json:"version"`
	VolumeClaimRef  work.ID  `json:"volumeClaimRef"`
	GroupRef        work.ID  `json:"groupRef"`
	BackupPolicyRef *work.ID `json:"backupPolicyRef,omitempty"`
}

// Parse decodes a declaration and returns the JSON pointer of the first rejected field, or "".
func Parse(name string, raw json.RawMessage) (Spec, string) {
	if !ValidName(name) {
		return Spec{}, "/metadata/name"
	}
	var spec Spec
	if jsonv2.Unmarshal(raw, &spec, jsonv2.RejectUnknownMembers(true)) != nil {
		return Spec{}, "/spec"
	}
	switch _, supported := Lookup(spec.Version); {
	case spec.Engine != PostgreSQL:
		return Spec{}, "/spec/engine"
	case !supported:
		return Spec{}, "/spec/version"
	case spec.VolumeClaimRef == (work.ID{}):
		return Spec{}, "/spec/volumeClaimRef"
	case spec.GroupRef == (work.ID{}):
		return Spec{}, "/spec/groupRef"
	case spec.BackupPolicyRef != nil:
		// Installation backup policies protect the control plane only.
		return Spec{}, "/spec/backupPolicyRef"
	}
	return spec, ""
}

func ValidName(name string) bool {
	canonical, err := validate.DNSName(name)
	return err == nil && canonical == name && !strings.Contains(name, ".") && len(name) <= MaxName
}

// PasswordKey is the environment-unique key of the platform-generated password secret.
func PasswordKey(name string) string {
	return "PG_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_PASSWORD"
}

// Volume is the resolved VolumeClaim that stores the database cluster.
type Volume struct {
	AccessMode string
	ServerRef  work.ID
}

type source struct {
	Image string `json:"image"`
}

type application struct {
	Source     source             `json:"source"`
	Services   map[string]service `json:"services"`
	Placements []placement        `json:"placements"`
}

type service struct {
	Type           string               `json:"type"`
	Availability   string               `json:"availability"`
	Image          string               `json:"image"`
	Ports          []servicePort        `json:"ports"`
	Env            map[string]secretRef `json:"env"`
	SecretDelivery map[string]string    `json:"secretDelivery"`
	Volumes        []volumeMount        `json:"volumes"`
}

type servicePort struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

type volumeMount struct {
	ClaimRef  work.ID `json:"claimRef"`
	MountPath string  `json:"mountPath"`
}

type placement struct {
	Name       string     `json:"name"`
	Service    string     `json:"service"`
	GroupRef   work.ID    `json:"groupRef"`
	Replicas   int        `json:"replicas"`
	Scheduling scheduling `json:"scheduling"`
}

type scheduling struct {
	ServerRef work.ID `json:"serverRef"`
}

type secretRef struct {
	SecretRef work.ID `json:"secretRef"`
}

// Render expands a parsed declaration into a single-writer Application pinned to
// the volume's server. The password reaches the container only as a file.
func Render(name string, spec Spec, volume Volume, password work.ID) (json.RawMessage, error) {
	return RenderImage(name, spec, volume, password, "")
}

// RenderImage optionally selects a digest-preserving mirror of the catalog image.
func RenderImage(name string, spec Spec, volume Volume, password work.ID, image string) (json.RawMessage, error) {
	release, supported := Lookup(spec.Version)
	switch {
	case !supported || spec.Engine != PostgreSQL || !ValidName(name) || spec.GroupRef == (work.ID{}) || spec.BackupPolicyRef != nil:
		return nil, ErrRelease
	case image != "" && !release.AcceptsImage(image):
		return nil, ErrRelease
	case spec.VolumeClaimRef == (work.ID{}) || volume.AccessMode != readWriteOnce || volume.ServerRef == (work.ID{}):
		return nil, ErrVolume
	case password == (work.ID{}):
		return nil, ErrPassword
	}
	if image != "" {
		release.Image = image
	}
	return json.Marshal(application{
		Source: source{Image: release.Image},
		Services: map[string]service{PostgreSQL: {
			Type: "worker", Availability: "stateful", Image: release.Image,
			Ports:          []servicePort{{Name: PostgreSQL, Port: Port, Protocol: "tcp"}},
			Env:            map[string]secretRef{PasswordEnv: {SecretRef: password}},
			SecretDelivery: map[string]string{PasswordEnv: "file"},
			Volumes:        []volumeMount{{ClaimRef: spec.VolumeClaimRef, MountPath: MountPath}},
		}},
		Placements: []placement{{
			Name: "primary", Service: PostgreSQL, GroupRef: spec.GroupRef, Replicas: 1,
			Scheduling: scheduling{ServerRef: volume.ServerRef},
		}},
	})
}

// Connection is the environment-scoped reference an application uses to reach a
// data service. It never carries the password, only the secret that holds it.
type Connection struct {
	Host              string  `json:"host"`
	Port              int     `json:"port"`
	Database          string  `json:"database"`
	User              string  `json:"user"`
	PasswordSecretRef work.ID `json:"passwordSecretRef"`
}

func NewConnection(name string, password work.ID) Connection {
	return Connection{Host: name, Port: Port, Database: Role, User: Role, PasswordSecretRef: password}
}

// URL is the password-free connection string.
func (c Connection) URL() string {
	return (&url.URL{
		Scheme: PostgreSQL, User: url.User(c.User), Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/" + c.Database,
	}).String()
}
