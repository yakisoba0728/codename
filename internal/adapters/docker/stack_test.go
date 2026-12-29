package docker

import (
	"maps"
	"slices"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

func TestStackRuntimeHonorsLimitsAndPrivateDNS(t *testing.T) {
	in := testPlacement()
	in.Docker.Stack = work.DockerStack{Project: "demo", Service: "api", CPUMillis: 500, MemoryBytes: 128 << 20,
		Environment: []work.PublicVariable{{Key: "MODE", Value: "prod"}}}
	options := client.ContainerCreateOptions{Config: &container.Config{Labels: containerLabels(in)}, HostConfig: &container.HostConfig{},
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{"net": {NetworkID: "net"}}}}
	if err := configureStack(in.Docker.Stack, "net", &options); err != nil {
		t.Fatal(err)
	}
	if options.HostConfig.Memory != 128<<20 || options.HostConfig.NanoCPUs != 500_000_000 || !slices.Equal(options.Config.Env, []string{"MODE=prod"}) ||
		!slices.Equal(options.NetworkingConfig.EndpointsConfig["net"].Aliases, []string{"api"}) {
		t.Fatal("Docker settings incomplete")
	}
	instance := healthyContainer(t, in)
	instance.HostConfig = options.HostConfig
	instance.Config = options.Config
	instance.NetworkSettings.Networks = options.NetworkingConfig.EndpointsConfig
	if !matchesContainer(instance, in, "net", "image-id") {
		t.Fatal("matching instance rejected")
	}
	options.HostConfig.Memory++
	if matchesContainer(instance, in, "net", "image-id") {
		t.Fatal("changed memory limit accepted")
	}
	in2 := testPlacement()
	in2.ApplicationID = work.ID{19}
	in2.Docker.Stack = work.DockerStack{Project: "demo", Service: "db"}
	if networkName(in2) != networkName(in) || !maps.Equal(networkScope(in), networkScope(in2)) ||
		maps.Equal(resourceLabels(in2), resourceLabels(in)) {
		t.Fatal("incorrect stack network or resource scope")
	}
	in2.Docker.Stack.Project = "other"
	if networkName(in2) == networkName(in) || maps.Equal(networkScope(in), networkScope(in2)) {
		t.Fatal("cross-stack network")
	}
	in2.Docker.Stack.Project = "demo"
	in2.Docker.EnvironmentID = work.ID{20}
	if networkName(in2) == networkName(in) || maps.Equal(networkScope(in), networkScope(in2)) {
		t.Fatal("cross-environment network")
	}
}
