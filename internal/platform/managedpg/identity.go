package managedpg

import (
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Instance identifies an exact catalog rendering. A service called
// "postgresql" or an Application with the same image alone is insufficient.
type Instance struct {
	Spec
	Release          Release
	Server, Password work.ID
}

func Inspect(name string, raw json.RawMessage) (Instance, bool) {
	var app application
	if !ValidName(name) || jsonv2.Unmarshal(raw, &app, jsonv2.RejectUnknownMembers(true)) != nil ||
		len(app.Services) != 1 || len(app.Placements) != 1 {
		return Instance{}, false
	}
	service, placement := app.Services[PostgreSQL], app.Placements[0]
	index := slices.IndexFunc(catalog, func(r Release) bool { return r.Image == app.Source.Image })
	if index < 0 || service.Image != app.Source.Image || service.Availability != "stateful" ||
		service.Type != "worker" || len(service.Ports) != 1 || service.Ports[0] != (servicePort{PostgreSQL, Port, "tcp"}) ||
		len(service.Env) != 1 || len(service.SecretDelivery) != 1 || service.SecretDelivery[PasswordEnv] != "file" ||
		len(service.Volumes) != 1 || service.Volumes[0].MountPath != MountPath {
		return Instance{}, false
	}
	secret, claim := service.Env[PasswordEnv].SecretRef, service.Volumes[0].ClaimRef
	if secret == (work.ID{}) || claim == (work.ID{}) || placement.Name != "primary" || placement.Service != PostgreSQL ||
		placement.Replicas != 1 || placement.GroupRef == (work.ID{}) || placement.Scheduling.ServerRef == (work.ID{}) {
		return Instance{}, false
	}
	release := catalog[index]
	return Instance{
		Spec:    Spec{Engine: PostgreSQL, Version: release.Version, VolumeClaimRef: claim, GroupRef: placement.GroupRef},
		Release: release, Server: placement.Scheduling.ServerRef, Password: secret,
	}, true
}

func (r Release) PinnedImage() (string, work.Digest, error) {
	image, err := validate.RegistryImage(r.Image)
	if err != nil || len(image.Digest) != hex.EncodedLen(len(work.Digest{})) {
		return "", work.Digest{}, ErrRelease
	}
	var digest work.Digest
	if _, err = hex.Decode(digest[:], []byte(image.Digest)); err != nil || digest == (work.Digest{}) {
		return "", work.Digest{}, ErrRelease
	}
	return strings.TrimPrefix(image.Origin, "https://") + "/" + image.Repository, digest, nil
}

// CatalogImage compares the repository as well as the immutable digest. A tag,
// a service name or a user-supplied path can never select this runtime profile.
func CatalogImage(repository string, digest work.Digest) bool {
	for _, release := range catalog {
		repo, pin, err := release.PinnedImage()
		if err == nil && repository == repo && digest == pin {
			return true
		}
	}
	return false
}

// ScratchPaths are private non-executable tmpfs mounts under a read-only root.
func ScratchPaths() []string { return []string{"/run/postgresql", "/tmp"} }

// RuntimeProfile is the only allowed combination of an exclusive volume and
// a file secret. Both signing and execution check the same narrow profile.
func RuntimeProfile(repository string, digest work.Digest, port uint32, availability, mount string, secrets []work.RuntimeSecret) bool {
	return port == Port && availability == "stateful" && mount == MountPath && len(secrets) == 1 &&
		secrets[0].Key == PasswordEnv && !secrets[0].Compat && secrets[0].Version != (work.ID{}) && CatalogImage(repository, digest)
}
