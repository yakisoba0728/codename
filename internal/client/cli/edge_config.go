package cli

import (
	"net/netip"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

var edgeOptions = []string{"edge-directory", "edge-listener", "edge-api", "edge-entry-point", "edge-acme-resolver", "edge-peer", "edge-reserved-host"}

func (s *session) addEdgeFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.String("uplink-address", "", s.message("Private IPv4 of this workload host", "워크로드 호스트의 사설 IPv4"))
	f.StringSlice("uplink-peer", nil, s.message("Allowed edge source IPv4, repeatable", "접근을 허용할 에지 출발지 IPv4, 반복 가능"))
	f.String("uplink-image", "", s.message("Relay image pinned as repository@sha256:digest", "다이제스트로 고정한 릴레이 이미지 (저장소@sha256:다이제스트)"))
	f.String("edge-directory", "", s.message("Absolute directory for the edge route store", "에지 라우트 전용 디렉터리의 절대 경로"))
	f.String("edge-listener", "127.0.0.1:443", s.message("Local HTTPS listener (loopback IP:port)", "로컬 HTTPS 리스너의 루프백 IP:포트"))
	f.String("edge-api", "127.0.0.1:8080", s.message("Local Traefik management listener (loopback IP:port)", "Traefik 관리 리스너의 루프백 IP:포트"))
	f.String("edge-entry-point", "websecure", s.message("Traefik HTTPS entry point", "Traefik HTTPS 진입점 이름"))
	f.String("edge-acme-resolver", "", s.message("ACME resolver configured in Traefik", "Traefik에 구성한 ACME 리졸버 이름"))
	f.StringSlice("edge-peer", nil, s.message("Approved private workload IP:port or IP:first-last, repeatable", "허용할 워크로드 사설 IP:포트 또는 IP:시작-끝, 반복 가능"))
	f.StringSlice("edge-reserved-host", nil, s.message("Host reserved for other services, repeatable", "다른 서비스가 사용하는 예약 호스트, 반복 가능"))
}

func edgeOptionsSelected(cmd *cobra.Command) bool {
	for _, name := range edgeOptions {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

func (config *nodeInstallConfig) configureRole(cmd *cobra.Command) error {
	f := cmd.Flags()
	if config.Role == "edge" {
		if f.Changed("node-docker-socket") || f.Changed("node-log-bytes") || uplinkOptionsSelected(cmd) {
			return issue(errcode.CLI001, "node.role", "")
		}
		return config.configureEdge(cmd)
	}
	if config.Role != "workload" || edgeOptionsSelected(cmd) {
		return issue(errcode.CLI001, "node.role", "")
	}
	config.DockerSocket, _ = f.GetString("node-docker-socket")
	if !nodePath(config.DockerSocket) {
		return invalidOption("node-docker-socket")
	}
	config.WorkloadLogBytes, _ = f.GetInt("node-log-bytes")
	if n := config.WorkloadLogBytes; n != -1 && n != 0 && (n < 64<<10 || n > 64<<20) {
		return invalidOption("node-log-bytes")
	}
	if uplinkOptionsSelected(cmd) {
		return config.configureUplink(cmd)
	}
	return nil
}

func uplinkOptionsSelected(cmd *cobra.Command) bool {
	f := cmd.Flags()
	return f.Changed("uplink-address") || f.Changed("uplink-peer") || f.Changed("uplink-image")
}

func (config *nodeInstallConfig) configureUplink(cmd *cobra.Command) error {
	f := cmd.Flags()
	address, _ := f.GetString("uplink-address")
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return invalidOption("uplink-address")
	}
	image, _ := f.GetString("uplink-image")
	uplink := &validate.DockerUplink{Address: ip, Image: image}
	peers, _ := f.GetStringSlice("uplink-peer")
	for _, raw := range peers {
		peer, err := netip.ParseAddr(raw)
		if err != nil {
			return invalidOption("uplink-peer")
		}
		uplink.Peers = append(uplink.Peers, peer)
	}
	if field := uplink.InvalidField(); field != "" {
		return invalidOption("uplink-" + field)
	}
	config.DockerUplink = uplink
	return nil
}

func (config *nodeInstallConfig) configureEdge(cmd *cobra.Command) error {
	f := cmd.Flags()
	edge := &validate.EdgeInstall{}
	edge.Directory, _ = f.GetString("edge-directory")
	edge.Listener, _ = f.GetString("edge-listener")
	edge.TraefikAPI, _ = f.GetString("edge-api")
	edge.EntryPoint, _ = f.GetString("edge-entry-point")
	edge.ACMEResolver, _ = f.GetString("edge-acme-resolver")
	edge.ReservedHosts, _ = f.GetStringSlice("edge-reserved-host")
	peers, _ := f.GetStringSlice("edge-peer")
	for _, raw := range peers {
		peer, err := parseEdgePeer(raw)
		if err != nil {
			return err
		}
		edge.PeerRanges = append(edge.PeerRanges, peer)
	}
	if field := edge.InvalidField(); field != "" {
		return invalidOption("edge-" + field)
	}
	config.Edge = edge
	return nil
}

func parseEdgePeer(raw string) (validate.EdgeInstallPeer, error) {
	address, last, span := strings.Cut(raw, "-")
	first, err := netip.ParseAddrPort(address)
	if err != nil {
		return validate.EdgeInstallPeer{}, invalidOption("edge-peer")
	}
	peer := validate.EdgeInstallPeer{Address: first.Addr(), First: first.Port(), Last: first.Port()}
	if span {
		port, err := strconv.ParseUint(last, 10, 16)
		if err != nil {
			return validate.EdgeInstallPeer{}, invalidOption("edge-peer")
		}
		peer.Last = uint16(port)
	}
	return peer, nil
}
