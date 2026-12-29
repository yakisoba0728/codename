package preview

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/validate"
)

// Publish receives hostnames from a verified manifest only. Its upstream is
// fixed to this listener when the local Traefik renderer is bound.
type Publish func(hosts []string) error

type Server struct {
	gate         *gate
	dial         dialPeer
	publish      Publish
	refreshMu    sync.Mutex
	lastConflict bool
}

// Check the local transport before accepting a gateway session. The
// enrollment-bound identity and trust generation are bound at startup.
func (cfg Config) ValidTransport() bool {
	return len(cfg.Key) == ed25519.PublicKeySize && [ed25519.PublicKeySize]byte(cfg.Key) != ([ed25519.PublicKeySize]byte{}) &&
		cfg.Listener.Addr().IsLoopback() && cfg.Listener.Addr().Zone() == "" && cfg.Listener.Port() != 0 &&
		allowedPeers(cfg) && filepath.IsAbs(cfg.StateFile) && filepath.Clean(cfg.StateFile) == cfg.StateFile && filepath.Base(cfg.StateFile) == previewaccess.StateFilename
}
func New(cfg Config, publish Publish) (*Server, error) {
	if cfg.Journal == nil || publish == nil || !cfg.Scope.Valid() || cfg.Trust <= 0 || !cfg.ValidTransport() {
		return nil, previewaccess.ErrDenied
	}
	cfg.Peers = slices.Clone(cfg.Peers)
	cfg.PeerRanges = slices.Clone(cfg.PeerRanges)
	cfg.Key = slices.Clone(cfg.Key)
	return &Server{gate: newGate(cfg), dial: privateDial, publish: publish}, nil
}

func readState(path string) (string, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	f, stat, err := validate.OpenRegular(root, filepath.Base(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if stat.Mode().Perm()&0o027 != 0 || stat.Size() <= 0 || stat.Size() > previewaccess.MaxState {
		return "", previewaccess.ErrDenied
	}
	raw, err := io.ReadAll(io.LimitReader(f, previewaccess.MaxState+1))
	if err != nil || len(raw) > previewaccess.MaxState {
		return "", previewaccess.ErrDenied
	}
	return string(raw), nil
}

func (s *Server) refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	data, err := readState(s.gate.config.StateFile)
	if err != nil {
		s.gate.invalidate()
		return previewaccess.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	err = s.gate.install(ctx, data)
	conflict := errors.Is(err, previewaccess.ErrConflict)
	if conflict && !s.lastConflict {
		slog.ErrorContext(ctx, "preview revocation sequence conflict", "organization", s.gate.config.Scope.Organization.String())
	}
	s.lastConflict = conflict
	return err
}

func (g *gate) hosts() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if g.closed || !now.Before(g.until) {
		return nil
	}
	var hosts []string
	for _, r := range g.state.Routes {
		if r.Until > now.UnixMicro() {
			hosts = append(hosts, r.Candidate.Host)
		}
	}
	slices.Sort(hosts)
	return hosts
}

func (s *Server) Serve(ctx context.Context) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.gate.config.Listener.String())
	if err != nil {
		return previewaccess.ErrDenied
	}
	return s.serve(ctx, listener)
}

func (s *Server) serve(ctx context.Context, listener net.Listener) (result error) {
	web := &http.Server{Handler: s, ConnContext: bindClient, BaseContext: func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	done := make(chan error, 1)
	go func() { done <- web.Serve(listener) }()
	defer func() {
		s.gate.close()
		result = errors.Join(result, web.Close(), s.publish(nil))
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var published []string
	for {
		_ = s.refresh(ctx)
		hosts := s.gate.hosts()
		if !slices.Equal(published, hosts) {
			if err := s.publish(hosts); err != nil {
				return previewaccess.ErrDenied
			}
			published = hosts
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-done:
			return err
		case <-ticker.C:
		}
	}
}
