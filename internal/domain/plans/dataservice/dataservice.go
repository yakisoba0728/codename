// Package dataservice applies plan-level checks to the shared PostgreSQL profile.
package dataservice

import (
	"encoding/json"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	Kind        = managedpg.Kind
	PostgreSQL  = managedpg.PostgreSQL
	Port        = managedpg.Port
	MountPath   = managedpg.MountPath
	PasswordEnv = managedpg.PasswordEnv
	Role        = managedpg.Role
)

var (
	ErrRelease  = managedpg.ErrRelease
	ErrVolume   = managedpg.ErrVolume
	ErrPassword = managedpg.ErrPassword
)

type Release = managedpg.Release
type Spec = managedpg.Spec
type Volume = managedpg.Volume
type Connection = managedpg.Connection

func Catalog() []Release             { return managedpg.Catalog() }
func PasswordKey(name string) string { return managedpg.PasswordKey(name) }
func NewConnection(name string, password work.ID) Connection {
	return managedpg.NewConnection(name, password)
}
func Parse(name string, raw json.RawMessage) (Spec, string) { return managedpg.Parse(name, raw) }

// Render reuses the exact profile used by the CLI without importing API types.
func Render(name string, spec Spec, volume Volume, password work.ID) (plans.SpecificationDocument, error) {
	raw, err := managedpg.Render(name, spec, volume, password)
	if err != nil {
		return plans.SpecificationDocument{}, err
	}
	return plans.SpecificationDocument{Kind: "Application", Name: name, Spec: raw}, nil
}

// Issue is a rejected field of one document in an environment specification.
type Issue struct {
	Key   string
	Field string
}

// Review checks every data service of an environment specification: the
// declaration parses, its rendered Application name is free, and no other
// Application or data service mounts its volume claim (F-PLC-009).
func Review(docs []plans.SpecificationDocument) []Issue {
	applications := make(map[string]bool)
	claimed := make(map[work.ID]bool)
	for _, doc := range docs {
		if doc.Kind != "Application" {
			continue
		}
		applications[doc.Name] = true
		var spec struct {
			Services map[string]struct{ Volumes []struct{ ClaimRef work.ID } }
		}
		if json.Unmarshal(doc.Spec, &spec) != nil {
			continue
		}
		for _, service := range spec.Services {
			for _, mount := range service.Volumes {
				claimed[mount.ClaimRef] = true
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
		case claimed[spec.VolumeClaimRef]:
			field = "/spec/volumeClaimRef"
		default:
			claimed[spec.VolumeClaimRef] = true
			continue
		}
		issues = append(issues, Issue{Key: doc.Key(), Field: field})
	}
	return issues
}
