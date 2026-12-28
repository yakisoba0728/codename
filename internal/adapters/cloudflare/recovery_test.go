package cloudflare_test

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/cloudflare"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit"
)

const connectionsPath = tunnelPath + "/connections"

func boundTunnel(t *testing.T, steps []exchange, routes ...cloudflare.IngressRoute) (*cloudflare.Tunnel, ports.OwnerProof) {
	t.Helper()
	owner := ports.OwnerProof{InstallationID: installation, Marker: "fixture-owner"}
	tunnel, err := newCloudflare(t, steps).Tunnel(cloudflare.TunnelBinding{
		Group: group, Owner: owner, Ref: tunnelID, Routes: routes,
	}, cloudflare.Rotation{})
	if err != nil {
		t.Fatal(err)
	}
	return tunnel, owner
}

func ownedTunnelCalls(calls ...exchange) []exchange {
	name := "codename-" + installation.String() + "-" + ports.ID(group).String()
	read := cf("GET", tunnelPath, jsonObject{"id": tunnelID, "name": name, "account_tag": accountID, "config_src": "cloudflare"})
	return append(append(tunnelPolicy(), read), calls...)
}

func TestTunnelAbsenceRequiresBoundResourceLookup(t *testing.T) {
	denied := providerFailure("GET", accountPath+"/tokens/verify", 404)
	steps := []exchange{denied, denied, denied}
	steps = append(steps, ownedTunnelCalls(providerFailure("GET", connectionsPath, 404))...)
	steps = append(steps, tunnelPolicy()...)
	steps = append(steps, providerFailure("GET", tunnelPath, 404))
	tunnel, owner := boundTunnel(t, steps)
	ctx := testkit.ProviderContext(t)
	for _, err := range []error{tunnel.DeleteOwned(ctx, tunnelID, owner), tunnel.DisconnectOwned(ctx, tunnelID, owner, "")} {
		testkit.CheckProviderFailure(t, err, 404, false, false)
	}
	for _, missing := range []bool{false, false, true} {
		_, err := tunnel.Connections(ctx, tunnelID)
		if err == nil || cloudflare.TunnelMissing(err) != missing {
			t.Fatalf("tunnel missing=%t, err=%v", missing, err)
		}
		testkit.CheckSecretCanary(t, canary, err)
	}
}

func TestTunnelConnectorObservationDistinguishesReconnectAndIncompleteEvidence(t *testing.T) {
	client := func(origin string, pending bool) jsonObject {
		return jsonObject{"id": tunnelID, "conns": []jsonObject{{
			"client_id": tunnelID, "origin_ip": origin, "is_pending_reconnect": pending,
		}}}
	}
	for _, tc := range []struct {
		name               string
		clients            []jsonObject
		connected, invalid bool
	}{
		{"empty", []jsonObject{}, false, false},
		{"pending", []jsonObject{client("10.10.0.2", true)}, false, false},
		{"connected", []jsonObject{client("10.10.0.2", false)}, true, false},
		{"missing connections", []jsonObject{{"id": tunnelID}}, false, true},
		{"unspecified origin", []jsonObject{client("0.0.0.0", false)}, false, true},
		{"partial list", []jsonObject{client("10.10.0.2", false), {}}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tunnel, _ := boundTunnel(t, ownedTunnelCalls(cf("GET", connectionsPath, tc.clients)))
			got, err := tunnel.Observe(testkit.ProviderContext(t), tunnelID)
			if (err != nil) != tc.invalid || got.ObservedAt.IsZero() != tc.invalid || got.Connected != tc.connected {
				t.Fatalf("observation=%+v, err=%v", got, err)
			}
		})
	}
}

func TestTunnelDisconnectReconcilesOnlyTheRequestedConnector(t *testing.T) {
	const previous = "10300000-0000-4000-8000-000000000006"
	const path = connectionsPath + "?client_id=" + previous
	for _, tc := range []struct {
		name      string
		status    int
		remaining string
		unknown   bool
	}{
		{"empty success", 204, "", false},
		{"lost response with replacement", 502, tunnelID, false},
		{"old connector still present", 404, previous, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := ownedTunnelCalls(providerFailure("DELETE", path, tc.status))
			if tc.remaining != "" {
				read := cf("GET", connectionsPath, []jsonObject{{"id": tc.remaining, "conns": []jsonObject{{
					"client_id": tc.remaining, "origin_ip": "10.10.0.3",
				}}}})
				steps = append(steps, ownedTunnelCalls(read)...)
			}
			tunnel, owner := boundTunnel(t, steps)
			err := tunnel.DisconnectOwned(testkit.ProviderContext(t), tunnelID, owner, previous)
			if tc.unknown {
				testkit.CheckProviderFailure(t, err, tc.status, false, true)
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIngressAdditionRequiresTheApprovedPredecessor(t *testing.T) {
	const path = tunnelPath + "/configurations"
	main := cloudflare.IngressRoute{Host: appHost, Target: netip.MustParseAddrPort("10.10.0.2:8080")}
	sibling := cloudflare.IngressRoute{Host: "other.example.test", Target: netip.MustParseAddrPort("10.10.0.3:8080")}
	intent := ports.IngressIntent{Version: 3, Host: main.Host, Target: main.Target}
	rule := func(route cloudflare.IngressRoute) jsonObject {
		return jsonObject{"hostname": route.Host, "service": "http://" + route.Target.String()}
	}
	last := jsonObject{"service": "http_status:404"}
	config := func(version int, rules ...jsonObject) jsonObject {
		return jsonObject{"tunnel_id": tunnelID, "source": "cloudflare", "version": version, "config": jsonObject{"ingress": rules}}
	}
	drift := rule(sibling)
	drift["originRequest"] = jsonObject{"httpHostHeader": "different.example.test"}
	for _, tc := range []struct {
		name    string
		current jsonObject
		write   bool
	}{
		{"approved sibling", config(3, rule(sibling), last), true},
		{"unapproved origin settings", config(3, drift, last), false},
		{"missing sibling", config(3, last), false},
		{"foreign ingress", config(3, jsonObject{"hostname": "foreign.example.test", "service": "http://10.1.2.3:80"}, last), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := ownedTunnelCalls(cf("GET", path, tc.current))
			if tc.write {
				steps = append(steps, cf("PUT", path, config(4, rule(main), rule(sibling), last)))
			}
			tunnel, _ := boundTunnel(t, steps, main, sibling)
			got, err := tunnel.ApplyIngress(testkit.ProviderContext(t), tunnelID, intent)
			if tc.write {
				if err != nil || got.Version != 4 {
					t.Fatalf("ingress receipt=%+v, err=%v", got, err)
				}
			} else if !errors.Is(err, errcode.TUN001) {
				t.Fatalf("unexpected replacement of a different ingress: %v", err)
			}
		})
	}
	tunnel, _ := boundTunnel(t, ownedTunnelCalls(providerFailure("GET", path, 404)), main)
	intent.Version = 0
	if err := tunnel.RemoveIngress(testkit.ProviderContext(t), tunnelID, intent); err != nil {
		t.Fatalf("cleanup of an unpublished first host failed: %v", err)
	}
}
