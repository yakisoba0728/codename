package validate

import (
	"encoding/hex"
	"net/netip"
	"slices"
	"strings"
)

// DockerUplink is the private data path from explicitly approved edge
// addresses to the published workload relay. Keep the installer and runtime
// on the same policy, even when the operator supplies a configuration file.
type DockerUplink struct {
	Address netip.Addr   `json:"address"`
	Peers   []netip.Addr `json:"peers"`
	Image   string       `json:"image"`
}

func (u DockerUplink) InvalidField() string {
	if !u.Address.Is4() || !PrivateBackendIP(u.Address) {
		return "address"
	}
	if len(u.Peers) == 0 || len(u.Peers) > 128 {
		return "peer"
	}
	for i, peer := range u.Peers {
		if !peer.Is4() || !PrivateBackendIP(peer) || slices.Contains(u.Peers[:i], peer) {
			return "peer"
		}
	}
	repository, digest, pinned := strings.Cut(u.Image, "@sha256:")
	if !pinned || !OCIRepository(repository) || len(digest) != 64 {
		return "image"
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "image"
	}
	return ""
}
