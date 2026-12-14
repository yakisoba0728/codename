// Package dataservice validates managed database declarations and renders them
// into the generic Application document that the deploy pipeline already runs.
package dataservice

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/domain/plans"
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
	PasswordEnv = "POSTGRES_PASSWORD"
	// Role is the image's default login role and database. Signed Docker work
	// carries no plain environment entries, so the rendering keeps the defaults.
	Role = "postgres"

	readWriteOnce = "ReadWriteOnce"
	// maxName keeps PasswordKey within the 64-character secret key limit.
	maxName = 64 - len("PG__PASSWORD")
)

var (
	ErrRelease  = errors.New("data service release is not in the catalog")
	ErrVolume   = errors.New("data service volume is not a pinned single-writer claim")
	ErrPassword = errors.New("data service password reference is missing")
)

// Release is one supported major version and its digest-pinned image.
type Release struct {
	Version string
	Image   string
}

// The pin matches the bundled control-plane PostgreSQL image (blueprint §11).
var catalog = []Release{{
	Version: "18",
	Image:   "docker.io/library/postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328",
}}

func Catalog() []Release { return slices.Clone(catalog) }

func lookup(version string) (Release, bool) {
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
	if !validName(name) {
		return Spec{}, "/metadata/name"
	}
	var spec Spec
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&spec) != nil || decoder.More() {
		return Spec{}, "/spec"
	}
	switch _, supported := lookup(spec.Version); {
	case spec.Engine != PostgreSQL:
		return Spec{}, "/spec/engine"
	case !supported:
		return Spec{}, "/spec/version"
	case spec.VolumeClaimRef == (work.ID{}):
		return Spec{}, "/spec/volumeClaimRef"
	case spec.GroupRef == (work.ID{}):
		return Spec{}, "/spec/groupRef"
	case spec.BackupPolicyRef != nil:
		// Application backups (F-BAK-001) are not wired yet; accepting the field would imply protection.
		return Spec{}, "/spec/backupPolicyRef"
	}
	return spec, ""
}

func validName(name string) bool {
	canonical, err := validate.DNSName(name)
	return err == nil && canonical == name && !strings.Contains(name, ".") && len(name) <= maxName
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

type application struct {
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
func Render(name string, spec Spec, volume Volume, password work.ID) (plans.SpecificationDocument, error) {
	release, supported := lookup(spec.Version)
	switch {
	case !supported:
		return plans.SpecificationDocument{}, ErrRelease
	case volume.AccessMode != readWriteOnce || volume.ServerRef == (work.ID{}):
		return plans.SpecificationDocument{}, ErrVolume
	case password == (work.ID{}):
		return plans.SpecificationDocument{}, ErrPassword
	}
	raw, err := json.Marshal(application{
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
	return plans.SpecificationDocument{Kind: "Application", Name: name, Spec: raw}, err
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

// Issue is a rejected field of one document in an environment specification.
type Issue struct {
	Key   string
	Field string
}

// Review checks every data service of an environment specification: the
// declaration parses, its rendered Application name is free, and no other
// Application or data service writes to its volume claim (F-PLC-009).
func Review(docs []plans.SpecificationDocument) []Issue {
	applications := make(map[string]bool)
	writers := make(map[work.ID]bool)
	for _, doc := range docs {
		if doc.Kind != "Application" {
			continue
		}
		applications[doc.Name] = true
		var spec struct {
			Services map[string]struct{ Volumes []volumeMount }
		}
		if json.Unmarshal(doc.Spec, &spec) != nil {
			continue
		}
		for _, service := range spec.Services {
			for _, mount := range service.Volumes {
				writers[mount.ClaimRef] = true
			}
		}
	}
	var issues []Issue
	for _, doc := range docs {
		if doc.Kind != Kind {
			continue
		}
		spec, field := Parse(doc.Name, doc.Spec)
		switch {
		case field != "":
		case applications[doc.Name]:
			field = "/metadata/name"
		case writers[spec.VolumeClaimRef]:
			field = "/spec/volumeClaimRef"
		default:
			writers[spec.VolumeClaimRef] = true
			continue
		}
		issues = append(issues, Issue{Key: doc.Key(), Field: field})
	}
	return issues
}
