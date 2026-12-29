//go:build integration

// Package acmefixture runs Pebble's HTTP-01 validation and Traefik on a disposable internal bridge.
package acmefixture

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/testcontainers/testcontainers-go"
)

// Bridge uses the caller's lab certificate for the ACME directory and management API only.
// Pebble creates a separate issuing root at startup.
type Bridge struct {
	Name, Prefix, Certs string
	Labels              map[string]string
}

// AgentNetwork lets the agent reach the lab's loopback gateway and forwarded Traefik ports.
// The optional public probe must never look up a fixture host through the runner's DNS.
func AgentNetwork(c *container.HostConfig, host string) {
	c.NetworkMode = "host"
	c.ExtraHosts = []string{host + ":127.0.0.1"}
	c.DNS = []netip.Addr{netip.MustParseAddr("127.0.0.1")}
}

const pebbleConfig = `{"pebble":{
	"listenAddress":"0.0.0.0:14000","managementListenAddress":"0.0.0.0:15000",
	"certificate":"/fixture/server.pem","privateKey":"/fixture/server.key",
	"httpPort":5002,"tlsPort":5001,"keyAlgorithm":"ecdsa",
	"profiles":{"default":{"description":"Codename HTTP-01 fixture","validityPeriod":900}}
}}`

func (b Bridge) start(t *testing.T, name, image string, args []string, configure func(*testcontainers.ContainerRequest)) testcontainers.Container {
	t.Helper()
	instance, err := testcontainers.Run(t.Context(), image, testcontainers.CustomizeRequestOption(func(r *testcontainers.GenericContainerRequest) error {
		r.Name, r.Labels, r.Networks, r.Cmd = b.Prefix+"-"+name, b.Labels, []string{b.Name}, args
		if configure != nil {
			configure(&r.ContainerRequest)
		}
		return nil
	}))
	testcontainers.CleanupContainer(t, instance, testcontainers.StopTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	info, err := instance.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for port, bindings := range info.NetworkSettings.Ports {
		if len(bindings) != 0 {
			t.Fatalf("%s published a private fixture port %s", name, port)
		}
	}
	return instance
}

// Authorities starts an isolated DNS server without default answers and a fresh CA that uses only that server.
func (b Bridge) Authorities(t *testing.T, dnsImage, pebbleImage string) (string, testcontainers.Container) {
	t.Helper()
	dns := b.start(t, "acme-dns", dnsImage, []string{
		"-defaultIPv4=", "-defaultIPv6=", "-http01=", "-https01=", "-tlsalpn01=",
	}, nil)
	dnsIP, err := dns.ContainerIP(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	config := t.TempDir()
	if err := os.WriteFile(filepath.Join(config, "pebble.json"), []byte(pebbleConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	pebble := b.start(t, "acme-ca", pebbleImage,
		[]string{"-config", "/config/pebble.json", "-dnsserver", net.JoinHostPort(dnsIP, "8053")},
		func(r *testcontainers.ContainerRequest) {
			r.NetworkAliases = map[string][]string{b.Name: {"pebble"}}
			r.Env = map[string]string{"PEBBLE_AUTHZREUSE": "0", "PEBBLE_VA_NOSLEEP": "1", "PEBBLE_WFE_NONCEREJECT": "0"}
			r.HostConfigModifier = func(c *container.HostConfig) {
				c.Mounts = []mount.Mount{
					{Type: mount.TypeBind, Source: filepath.Join(b.Certs, "server.pem"), Target: "/fixture/server.pem", ReadOnly: true},
					{Type: mount.TypeBind, Source: filepath.Join(b.Certs, "server.key"), Target: "/fixture/server.key", ReadOnly: true},
					{Type: mount.TypeBind, Source: config, Target: "/config", ReadOnly: true},
				}
			}
		})
	return dnsIP, pebble
}

// Edge starts with an empty ACME store and no static route certificate.
func (b Bridge) Edge(t *testing.T, image, dynamic, storage, managementEntryPoint string) testcontainers.Container {
	t.Helper()
	if err := os.WriteFile(filepath.Join(storage, "acme.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return b.start(t, "acme-edge", image, []string{
		"--entrypoints.challenge.address=:5002", "--entrypoints.public.address=:8443",
		"--providers.file.directory=/dynamic", "--api.insecure=true", managementEntryPoint, "--log.level=INFO",
		"--certificatesresolvers.pebble.acme.email=acme@r5b.test",
		"--certificatesresolvers.pebble.acme.caserver=https://pebble:14000/dir",
		"--certificatesresolvers.pebble.acme.storage=/storage/acme.json",
		"--certificatesresolvers.pebble.acme.certificatesduration=1",
		"--certificatesresolvers.pebble.acme.httpchallenge.entrypoint=challenge",
	}, func(r *testcontainers.ContainerRequest) {
		r.Env = map[string]string{"LEGO_CA_CERTIFICATES": "/fixture/ca.pem"}
		r.HostConfigModifier = func(c *container.HostConfig) {
			c.Mounts = []mount.Mount{
				{Type: mount.TypeBind, Source: dynamic, Target: "/dynamic", ReadOnly: true},
				{Type: mount.TypeBind, Source: storage, Target: "/storage"},
				{Type: mount.TypeBind, Source: filepath.Join(b.Certs, "ca.pem"), Target: "/fixture/ca.pem", ReadOnly: true},
			}
		}
	})
}
