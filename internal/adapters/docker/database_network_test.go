package docker

import (
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

func linkedPlacement(t *testing.T) (runtime.ResolvedPlacement, runtime.ResolvedPlacement) {
	t.Helper()
	server := postgresPlacement(t)
	app := testPlacement()
	app.ApplicationID = work.ID{21}
	app.Docker.Secrets = []work.RuntimeSecret{server.Docker.Secrets[0]}
	app.Docker.SecretScope = server.Docker.SecretScope
	db := server.ApplicationID.String()
	app.Docker.Stack = work.DockerStack{Database: db, Environment: work.SortedVariables(map[string]string{
		"PGHOST": work.DatabaseHost(db), "PGUSER": "postgres", "PGPORT": "5432", "PGDATABASE": "postgres",
	})}
	return server, app
}

func TestDatabaseBridgeRequiresMatchingPrivateScopeAndSingleClient(t *testing.T) {
	db, app := linkedPlacement(t)
	if networkName(db) != networkName(app) || networkName(app) == networkName(testPlacement()) || !labelsMatch(networkScope(db), networkScope(app)) {
		t.Fatal("database bridge scope")
	}
	members := []container.Summary{{ID: "db", State: container.StateRunning, Labels: containerLabels(db)}, {ID: "api", State: container.StateRunning, Labels: containerLabels(app)}}
	for _, in := range []runtime.ResolvedPlacement{db, app} {
		if id, ok := databaseMembers(in, members); !ok || id != "db" {
			t.Fatal("matching authorized pair rejected")
		}
	}
	for _, key := range []string{ownerLabel, orgLabel, envLabel, targetLabel, dbProjectLabel, dbApplicationLabel, dbVersionLabel, secretBindingLabel, digestLabel, dbServerLabel} {
		labels := members[0].Labels
		saved := labels[key]
		labels[key] = "different"
		if _, ok := databaseMembers(app, members); ok {
			t.Fatalf("accepted drift in %s", key)
		}
		labels[key] = saved
	}
	other := app
	other.ApplicationID = work.ID{32}
	if _, ok := databaseMembers(other, members); ok {
		t.Fatal("a second application could join")
	}
	members = append(members, container.Summary{ID: "other", Labels: containerLabels(other)})
	if _, ok := databaseMembers(db, members); ok {
		t.Fatal("database joined two consumer applications")
	}
}

func TestDatabaseClientCannotCreateABridgeOrJoinAnUnreadyServer(t *testing.T) {
	db, app := linkedPlacement(t)
	item := container.InspectResponse{ID: "db", State: &container.State{Status: container.StateRunning, Running: true, Health: &container.Health{Status: container.Healthy}},
		Config: &container.Config{Labels: containerLabels(db), Healthcheck: databaseHealth(), Entrypoint: []string{runtime.WorkloadEntrypoint, "docker-entrypoint", "-POSTGRES_PASSWORD", "--"},
			Env: []string{"POSTGRES_PASSWORD_FILE=/run/secrets/POSTGRES_PASSWORD"}}, HostConfig: &container.HostConfig{},
		NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{"database": {NetworkID: "bridge", Aliases: []string{work.DatabaseHost(db.ApplicationID.String())}}}}}
	list := get("/containers/json", jsonBody(t, []container.Summary{{ID: "db", State: container.StateRunning, Labels: item.Config.Labels}}))
	healthy := get("/containers/db/json", jsonBody(t, item))
	item.State.Health.Status = container.Starting
	e := fakeExecutor(t, list, healthy, list, get("/containers/db/json", jsonBody(t, item)))
	if _, err := e.ensureNetwork(t.Context(), app, ""); !errors.Is(err, errcode.RES002) {
		t.Fatal("created a database network for an unbound client")
	}
	if id, err := e.ensureNetwork(t.Context(), app, "bridge"); err != nil || id != "bridge" {
		t.Fatal("ready database rejected", err)
	}
	if _, err := e.ensureNetwork(t.Context(), app, "bridge"); !errors.Is(err, errcode.RES002) {
		t.Fatal("starting database accepted")
	}
	if err := e.removeNetwork(t.Context(), app); err != nil {
		t.Fatal("client attempted to delete the database bridge")
	}
}

func TestDatabaseHasInternalDNSAndReadinessWithoutAnUplink(t *testing.T) {
	db, _ := linkedPlacement(t)
	options := client.ContainerCreateOptions{Config: &container.Config{Labels: containerLabels(db)}, NetworkingConfig: &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{"bridge": {NetworkID: "bridge"}},
	}}
	configureDatabase(db, "bridge", &options)
	aliases := options.NetworkingConfig.EndpointsConfig["bridge"].Aliases
	if len(aliases) != 1 || aliases[0] != work.DatabaseHost(db.ApplicationID.String()) || !strings.Contains(strings.Join(options.Config.Healthcheck.Test, " "), "pg_isready") {
		t.Fatal("missing DNS alias or database readiness")
	}
	e := fakeExecutor(t)
	e.uplink = &UplinkOptions{}
	item := container.InspectResponse{Config: options.Config, State: &container.State{Status: container.StateRunning, Running: true, Health: &container.Health{Status: container.Healthy}}}
	replica := runtime.DockerReplica{Running: true}
	if relay, err := e.observeUplink(t.Context(), item, &replica); err != nil || relay != nil {
		t.Fatal("postgres received an uplink")
	}
	if !e.replicaReady(t.Context(), item, replica, nil) {
		t.Fatal("healthy database did not become ready")
	}
	item.State.Health.Status = container.Unhealthy
	if e.replicaReady(t.Context(), item, replica, nil) {
		t.Fatal("unhealthy database became ready")
	}
}
