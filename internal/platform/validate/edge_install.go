package validate

import (
	"net/netip"
	"path"
	"regexp"
	"strings"
)

// EdgeInstall is the public part of a Docker edge installation. Only the
// Traefik file provider, local listeners and approved backend ranges cross
// the node installation boundary. Credentials stay with the local services.
type EdgeInstall struct {
	Directory     string            `json:"directory"`
	Listener      string            `json:"listener"`
	TraefikAPI    string            `json:"traefikApi"`
	EntryPoint    string            `json:"entryPoint"`
	ACMEResolver  string            `json:"acmeResolver"`
	PeerRanges    []EdgeInstallPeer `json:"peerRanges"`
	ReservedHosts []string          `json:"reservedHosts,omitempty"`
}

type EdgeInstallPeer struct {
	Address netip.Addr `json:"address"`
	First   uint16     `json:"first"`
	Last    uint16     `json:"last"`
}

var edgeComponent = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,62}$`)

func edgeLocalAddress(value string) (netip.AddrPort, bool) {
	address, err := netip.ParseAddrPort(value)
	if err != nil || address.Addr().Zone() != "" || !address.Addr().IsLoopback() || address.Port() == 0 {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(address.Addr().Unmap(), address.Port()), true
}

// InvalidField returns a fixed option name. Never quote a value from an
// untrusted configuration in a diagnostic.
func (edge EdgeInstall) InvalidField() string {
	if !path.IsAbs(edge.Directory) || path.Clean(edge.Directory) != edge.Directory || edge.Directory == "/" ||
		Text(edge.Directory, 4096) != nil || strings.ContainsAny(edge.Directory, "'\r\n\x00") {
		return "directory"
	}
	listener, ok := edgeLocalAddress(edge.Listener)
	if !ok {
		return "listener"
	}
	if api, ok := edgeLocalAddress(edge.TraefikAPI); !ok || api == listener {
		return "api"
	}
	if !edgeComponent.MatchString(edge.EntryPoint) || edge.EntryPoint == "traefik" {
		return "entry-point"
	}
	if !edgeComponent.MatchString(edge.ACMEResolver) {
		return "acme-resolver"
	}
	if len(edge.PeerRanges) == 0 {
		return "peer"
	}
	for _, peer := range edge.PeerRanges {
		if !PrivateBackendIP(peer.Address) || peer.First == 0 || peer.First > peer.Last {
			return "peer"
		}
	}
	for _, host := range edge.ReservedHosts {
		if !ApplicationHostname(host) {
			return "reserved-host"
		}
	}
	return ""
}
