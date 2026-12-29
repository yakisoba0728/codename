package bootstrap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"math"
	"net/netip"

	"github.com/codename-dev/codename/internal/adapters/traefik"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	preview "github.com/codename-dev/codename/internal/transport/egress/preview"
)

type EdgePreviewConfig struct {
	Group        work.ID        `json:"groupId"`
	Zone         string         `json:"zone"`
	Listener     netip.AddrPort `json:"listener"`
	PublicKey    string         `json:"publicKey"`
	StateFile    string         `json:"stateFile"`
	PublishHTTPS bool           `json:"publishHttps"`
}

func (p *EdgePreviewConfig) zone() string {
	if p == nil {
		return ""
	}
	return p.Zone
}

type previewRuntime struct {
	config  preview.Config
	publish preview.Publish
}

func (c *RuntimeComponents) preparePreview(cfg RuntimeConfig, renderer *traefik.Renderer) error {
	edge := cfg.Edge
	p := edge.Preview
	if p == nil {
		return nil
	}
	key, err := hex.DecodeString(p.PublicKey)
	if err != nil || hex.EncodeToString(key) != p.PublicKey || !p.PublishHTTPS || c.Journal == nil ||
		p.Group == (work.ID{}) || p.Zone == "" || previewPortInUse(p.Listener, edge) {
		return errcode.AGENT001
	}
	listener := p.Listener
	transport := preview.Config{
		Scope:    previewaccess.Scope{Installation: cfg.Installation, Group: p.Group, Agent: cfg.Target.AgentID, Zone: p.Zone},
		Listener: listener, StateFile: p.StateFile, Key: key, Peers: edge.Peers, PeerRanges: edge.PeerRanges,
	}
	if !transport.ValidTransport() {
		return errcode.AGENT001
	}
	c.preview = &previewRuntime{config: transport, publish: func(hosts []string) error { return renderer.PublishPreviews(listener, hosts) }}
	return nil
}

func previewPortInUse(listener netip.AddrPort, edge *EdgeRuntimeConfig) bool {
	addresses := []string{edge.Listener, edge.TraefikAPI}
	if edge.Tunnel != nil {
		addresses = append(addresses, edge.Tunnel.Listener, edge.Tunnel.TraefikAPI)
	}
	for _, raw := range addresses {
		addr, err := netip.ParseAddrPort(raw)
		if err == nil && addr.Port() == listener.Port() && addr.Addr().Unmap() == listener.Addr().Unmap() {
			return true
		}
	}
	return false
}

// Never run a preview proxy detached from the enrolled edge runtime. The
// single-use exchange journal belongs to this enrollment, not a browser.
func (c RuntimeComponents) servePreview(ctx context.Context, org work.ID, trust, enrollment uint64, workKey string, serve func(context.Context) error) error {
	if c.preview == nil {
		return serve(ctx)
	}
	cfg := c.preview.config
	workPublic, err := hex.DecodeString(workKey)
	if err != nil || len(workPublic) != ed25519.PublicKeySize || bytes.Equal(workPublic, cfg.Key) || trust > math.MaxInt64 || enrollment > math.MaxInt64 {
		return errcode.AGENT001
	}
	cfg.Scope.Organization, cfg.Scope.Enrollment, cfg.Trust = org, int64(enrollment), int64(trust)
	cfg.Journal = c.Journal
	proxy, err := preview.New(cfg, c.preview.publish)
	if err != nil {
		return errcode.AGENT001
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- proxy.Serve(ctx) }()
	go func() { done <- serve(ctx) }()
	result := <-done
	cancel()
	return errors.Join(result, <-done)
}
