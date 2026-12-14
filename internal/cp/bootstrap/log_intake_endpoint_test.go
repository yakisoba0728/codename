package bootstrap

import (
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/codename-dev/codename/internal/transport/cpipc"
)

func TestLogIntakeEndpointTurnsOnOnlyForLogSettings(t *testing.T) {
	peer := strconv.Itoa(os.Geteuid() + 1)
	for _, role := range []struct{ name, logPeer, installerPeer string }{
		{"worker", "CODENAME_LOG_GATEWAY_UID", "CODENAME_GATEWAY_UID"},
		{"gateway", "CODENAME_LOG_WORKER_UID", "CODENAME_WORKER_UID"},
	} {
		for _, tc := range []struct {
			name string
			env  map[string]string
			want *cpipc.Endpoint
			err  error
		}{
			{name: "installer UID alone", env: map[string]string{role.installerPeer: peer}},
			{name: "shipped drop-in", env: map[string]string{"CODENAME_LOG_INTAKE_SOCKET": DefaultLogIntakeSocket, role.installerPeer: peer},
				want: &cpipc.Endpoint{Path: DefaultLogIntakeSocket, PeerUID: uint32(os.Geteuid() + 1)}},
			{name: "log peer UID", env: map[string]string{role.logPeer: peer},
				want: &cpipc.Endpoint{Path: DefaultLogIntakeSocket, PeerUID: uint32(os.Geteuid() + 1)}},
			{name: "socket without a peer", env: map[string]string{"CODENAME_LOG_INTAKE_SOCKET": DefaultLogIntakeSocket}, err: cpipc.ErrConfig},
		} {
			t.Run(role.name+"/"+tc.name, func(t *testing.T) {
				for _, name := range []string{"CODENAME_LOG_INTAKE_SOCKET", role.logPeer, role.installerPeer} {
					t.Setenv(name, tc.env[name])
				}
				got, err := logIntakeEndpoint(role.logPeer, role.installerPeer)
				if !errors.Is(err, tc.err) || (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
					t.Fatalf("logIntakeEndpoint = %+v, %v; want %+v, %v", got, err, tc.want, tc.err)
				}
			})
		}
	}
}
