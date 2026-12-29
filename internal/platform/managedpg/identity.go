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
	index := slices.IndexFunc(catalog, func(r Release) bool { return r.AcceptsImage(app.Source.Image) })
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
	release.Image = app.Source.Image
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

// CatalogImage recognizes only the original upstream repository and pin.
func CatalogImage(repository string, digest work.Digest) bool {
	for _, release := range catalog {
		repo, pin, err := release.PinnedImage()
		if err == nil && repository == repo && digest == pin {
			return true
		}
	}
	return false
}

// AcceptsImage allows an operator to publish the required OCI approval in
// their own repository. A mirror must preserve the original index digest,
// with no tag or aliases. The normal registry scope, generation, signature
// and pull checks still bind the selected repository to every deployment.
func (r Release) AcceptsImage(image string) bool {
	if image == r.Image {
		return true
	}
	_, pin, err := r.PinnedImage()
	if err != nil {
		return false
	}
	repo, ok := strings.CutSuffix(image, "@sha256:"+pin.String())
	return ok && mirrorRepository(repo)
}

func mirrorRepository(repo string) bool {
	// The official library namespace is reserved for the upstream catalog.
	if strings.HasPrefix(repo, "docker.io/library/") || !validate.OCIRepository(repo) {
		return false
	}
	ref, err := validate.RegistryImage(repo)
	return err == nil && strings.TrimPrefix(ref.Origin, "https://")+"/"+ref.Repository == repo
}

// PinnedRepository validates the canonical repository carried in signed work.
// The tag has already been removed from the upstream reference at this point.
func PinnedRepository(repository string, digest work.Digest) bool {
	if CatalogImage(repository, digest) {
		return true
	}
	return mirrorRepository(repository) && slices.ContainsFunc(catalog, func(r Release) bool {
		_, pin, err := r.PinnedImage()
		return err == nil && pin == digest
	})
}

// ScratchPaths are private non-executable tmpfs mounts under a read-only root.
func ScratchPaths() []string { return []string{"/run/postgresql", "/tmp"} }

// RuntimeProfile is the only allowed combination of an exclusive volume and
// a file secret. Both signing and execution check the same narrow profile.
func RuntimeProfile(repository string, digest work.Digest, port uint32, availability, mount string, secrets []work.RuntimeSecret) bool {
	return port == Port && availability == "stateful" && mount == MountPath && len(secrets) == 1 &&
		secrets[0].Key == PasswordEnv && !secrets[0].Compat && secrets[0].Version != (work.ID{}) && PinnedRepository(repository, digest)
}
