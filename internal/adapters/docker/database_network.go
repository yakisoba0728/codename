package docker

import (
	"context"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	dbApplicationLabel = "codename.example/postgresql-application"
	dbProjectLabel     = "codename.example/postgresql-project"
	dbVersionLabel     = "codename.example/postgresql-binding"
	dbServerLabel      = "codename.example/postgresql-server"
	dbMirrorLabel      = "codename.example/postgresql-mirror"
)

func databaseApplication(input runtime.ResolvedPlacement) string {
	if runtime.ManagedPostgreSQL(input) {
		return input.ApplicationID.String()
	}
	return input.Docker.Stack.Database
}

func databaseCredential(input runtime.ResolvedPlacement) string {
	for _, ref := range input.Docker.Secrets {
		if ref.Key == work.DatabasePasswordKey && !ref.Compat && ref.Version != (work.ID{}) {
			return secretBindingDigest([]work.RuntimeSecret{ref})
		}
	}
	return ""
}

func addDatabaseLabels(input runtime.ResolvedPlacement, labels map[string]string) {
	if id := databaseApplication(input); id != "" {
		labels[dbApplicationLabel] = id
		labels[dbProjectLabel] = input.Docker.SecretScope.Project.String()
		labels[dbVersionLabel] = databaseCredential(input)
		if runtime.ManagedPostgreSQL(input) {
			labels[dbServerLabel] = "18"
			if !managedpg.CatalogImage(input.Docker.Repository, input.ImageDigest) {
				labels[dbMirrorLabel] = input.Docker.Repository
			}
		}
	}
}

func databaseHealth() *container.HealthConfig {
	return &container.HealthConfig{
		Test:     []string{"CMD", "/usr/lib/postgresql/18/bin/pg_isready", "--quiet", "--host=127.0.0.1", "--port=5432", "--username=postgres", "--dbname=postgres"},
		Interval: 2 * time.Second, Timeout: 2 * time.Second, StartPeriod: 10 * time.Second, Retries: 5,
	}
}

func configureDatabase(input runtime.ResolvedPlacement, netID string, options *client.ContainerCreateOptions) {
	if runtime.ManagedPostgreSQL(input) {
		options.Config.Healthcheck = databaseHealth()
		options.NetworkingConfig.EndpointsConfig[netID].Aliases = []string{work.DatabaseHost(input.ApplicationID.String())}
	}
}

func databaseHealthy(item container.InspectResponse) bool {
	return item.Config != nil && item.Config.Labels[dbServerLabel] == "18" && item.Config.Healthcheck != nil &&
		slices.Equal(item.Config.Healthcheck.Test, databaseHealth().Test) && item.State != nil && runningWorkload(item.State) &&
		item.State.Health != nil && item.State.Health.Status == container.Healthy
}

func matchesDatabaseContainer(item container.InspectResponse, input runtime.ResolvedPlacement, aliases []string) bool {
	id := databaseApplication(input)
	labels := item.Config.Labels
	if id == "" {
		return labels[dbApplicationLabel] == "" && labels[dbServerLabel] == ""
	}
	expected := make(map[string]string)
	addDatabaseLabels(input, expected)
	if !labelsMatch(labels, expected) || labels[dbServerLabel] != expected[dbServerLabel] || labels[dbMirrorLabel] != expected[dbMirrorLabel] {
		return false
	}
	if !runtime.ManagedPostgreSQL(input) {
		return true
	}
	return slices.Contains(aliases, work.DatabaseHost(id)) && item.Config.Healthcheck != nil &&
		slices.Equal(item.Config.Healthcheck.Test, databaseHealth().Test) && labels[uplinkEnabledLabel] == ""
}

// A named, internal bridge belongs to exactly one database and at most one
// explicitly bound application. The executor's transition lock covers this
// inventory check and container creation. Matching a bridge name alone is
// never authorization. Even an older revision must hold the same credential.
func (e *Executor) checkDatabasePeers(ctx context.Context, input runtime.ResolvedPlacement, networkID string) error {
	database := databaseApplication(input)
	if database == "" {
		return nil
	}
	if input.Docker.SecretScope.Project == (work.ID{}) || databaseCredential(input) == "" {
		return policy()
	}
	list, err := e.engine.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("network", networkID)})
	if err != nil {
		return unknown(ctx)
	}
	id, ok := databaseMembers(input, list.Items)
	if !ok {
		return conflict()
	}
	if runtime.ManagedPostgreSQL(input) {
		return nil
	}
	if id == "" || database == input.ApplicationID.String() {
		return conflict()
	}
	item, err := e.inspectContainer(ctx, id)
	if err != nil {
		return err
	}
	if item.ID != id || !databaseHealthy(item) || !databaseContainer(item, managedpg.MountPath) || !databaseEndpoint(item, database, networkID) {
		return conflict()
	}
	return nil
}

func databaseEndpoint(item container.InspectResponse, database, networkID string) bool {
	if item.NetworkSettings == nil || len(item.NetworkSettings.Networks) != 1 || item.HostConfig == nil || len(item.HostConfig.PortBindings) != 0 {
		return false
	}
	for _, endpoint := range item.NetworkSettings.Networks {
		return endpoint != nil && endpoint.NetworkID == networkID && slices.Contains(endpoint.Aliases, work.DatabaseHost(database))
	}
	return false
}

type databaseRoster struct {
	db, consumer   string
	owner, binding map[string]string
}

func databaseMembers(input runtime.ResolvedPlacement, items []container.Summary) (string, bool) {
	db := databaseApplication(input)
	r := databaseRoster{db: db, owner: scope(input), binding: map[string]string{
		dbApplicationLabel: db, dbProjectLabel: input.Docker.SecretScope.Project.String(), dbVersionLabel: databaseCredential(input),
	}}
	if !runtime.ManagedPostgreSQL(input) {
		r.consumer = input.ApplicationID.String()
	}
	delete(r.owner, appLabel)
	active := ""
	for _, member := range items {
		if !r.accept(member.Labels, items) {
			return "", false
		}
		if member.Labels[appLabel] == db && member.State == container.StateRunning {
			if active != "" || member.ID == "" {
				return "", false
			}
			active = member.ID
		}
	}
	return active, true
}

func (r *databaseRoster) accept(labels map[string]string, items []container.Summary) bool {
	app := labels[appLabel]
	if !labelsMatch(labels, r.owner) || !work.ValidDatabaseApplication(app) {
		return false
	}
	if app != r.db {
		if r.consumer != "" && r.consumer != app {
			return false
		}
		r.consumer = app
		if relay := labels[uplinkContainerLabel]; relay != "" {
			return slices.ContainsFunc(items, func(other container.Summary) bool {
				return other.ID == relay && other.Labels[appLabel] == app && other.Labels[uplinkEnabledLabel] == "true" &&
					labels[uplinkResourceLabel] != "" && labels[uplinkResourceLabel] == other.Labels[resourceLabel]
			})
		}
	}
	return labelsMatch(labels, r.binding) && validDatabaseMember(labels, app == r.db)
}

func validDatabaseMember(labels map[string]string, server bool) bool {
	if labels[secretWrapperLabel] != "true" || labels[secretBindingLabel] == "" {
		return false
	}
	if !server {
		return labels[dbServerLabel] == ""
	}
	release, _ := managedpg.Lookup("18")
	_, digest, err := release.PinnedImage()
	mirror := labels[dbMirrorLabel]
	return err == nil && (mirror == "" || managedpg.PinnedRepository(mirror, digest)) &&
		labels[dbServerLabel] == "18" && labels[secretBindingLabel] == labels[dbVersionLabel] &&
		labels[digestLabel] == digest.String() && labels[uplinkEnabledLabel] == ""
}
