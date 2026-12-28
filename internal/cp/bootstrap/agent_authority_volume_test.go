package bootstrap

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func TestDockerSessionCapabilitiesRecordVolumesOnlyFromAWorkloadHello(t *testing.T) {
	base, serving, volume := work.DockerRevisionCapability, agentwire.DockerServingCapability, agentwire.DockerVolumeCapability
	for _, tc := range []struct {
		name                     string
		roles, capabilities      []string
		docker, servingOK, volOK bool
	}{
		{"full docker hello", []string{"workload"}, []string{base, serving, volume}, true, true, true},
		{"no volume capability", []string{"workload"}, []string{base, serving}, true, true, false},
		{"volume without the base capability", []string{"workload"}, []string{volume, serving}, false, false, false},
		{"nothing advertised", []string{"workload"}, nil, false, false, false},
		{"another role", []string{"edge"}, []string{base, serving, volume}, false, false, false},
		{"workload plus another role", []string{"workload", "edge"}, []string{base, serving, volume}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			docker, servingGot, volumes := dockerSessionCapabilities(tc.roles, tc.capabilities)
			if docker != tc.docker || servingGot != tc.servingOK || volumes != tc.volOK {
				t.Fatalf("got docker=%v serving=%v volumes=%v, want %v %v %v", docker, servingGot, volumes, tc.docker, tc.servingOK, tc.volOK)
			}
		})
	}
}
