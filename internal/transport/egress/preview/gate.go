// Package preview is the loopback-only data plane for a single pinned edge.
// Application traffic never makes a control-plane request.
package preview

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

type Config struct {
	Journal    runtime.PreviewJournal
	Scope      previewaccess.Scope
	Trust      int64
	Key        ed25519.PublicKey
	Listener   netip.AddrPort
	StateFile  string
	Peers      []netip.AddrPort
	PeerRanges []runtime.EdgePeerRange
}

type session struct {
	ticket previewaccess.Ticket
	until  time.Time
}

type gate struct {
	config      Config
	journal     runtime.PreviewJournal
	now         func() time.Time
	updates     sync.Mutex
	mu          sync.Mutex
	state       previewaccess.State
	until       time.Time
	fingerprint [sha256.Size]byte
	sessions    map[[sha256.Size]byte]session
	running     map[*flow]session
	timer       *time.Timer
	closed      bool
}

func newGate(cfg Config) *gate {
	return &gate{config: cfg, journal: cfg.Journal, now: time.Now, sessions: make(map[[sha256.Size]byte]session), running: make(map[*flow]session)}
}

func (g *gate) install(ctx context.Context, encoded string) error {
	g.updates.Lock()
	defer g.updates.Unlock()
	received := g.now()
	fingerprint := sha256.Sum256([]byte(encoded))
	g.mu.Lock()
	same, active := fingerprint == g.fingerprint, !g.closed && received.Before(g.until)
	g.mu.Unlock()
	// A re-read must not extend the original monotonic deadline, even
	// when the local clock trails the signer's timestamp.
	if same {
		if !active {
			return previewaccess.ErrStale
		}
		return nil
	}
	next, err := previewaccess.VerifyState(encoded, g.config.Key, received)
	if err != nil || next.Scope != g.config.Scope {
		g.invalidate()
		return previewaccess.ErrDenied
	}
	if next.Trust < g.config.Trust {
		return previewaccess.ErrStale
	}
	if err := g.journal.AdvancePreview(ctx, next.Scope.Organization, next.Floor()); err != nil {
		if !errors.Is(err, previewaccess.ErrStale) {
			g.invalidate()
		}
		return err
	}
	if next.Trust != g.config.Trust {
		// A newer generation fences this runtime, including on restart.
		g.invalidate()
		return previewaccess.ErrDenied
	}
	for _, route := range next.Routes {
		if !runtime.EdgePeerAllowed(g.config.Peers, g.config.PeerRanges, route.Backend) {
			g.invalidate()
			return previewaccess.ErrDenied
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return previewaccess.ErrDenied
	}
	// A gap cannot be healed retroactively by a new lease.
	now := g.now()
	g.prune(now)
	g.fingerprint, g.state, g.until = fingerprint, next, next.Deadline(received)
	g.prune(now)
	return nil
}

func (g *gate) invalidate() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.until = time.Time{}
	g.prune(g.now())
}

func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	g.prune(g.now())
}

func (g *gate) route(s session, now time.Time) (previewaccess.Route, bool) {
	if g.closed || !now.Before(g.until) || !now.Before(s.until) {
		return previewaccess.Route{}, false
	}
	return g.state.Allows(s.ticket, now)
}

func (g *gate) expire() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune(g.now())
}

// Called under mu. The deadline applies to existing streams as well as new
// requests. A revoked or expired session cannot reappear after a refresh.
func (g *gate) prune(now time.Time) {
	if g.timer != nil {
		g.timer.Stop()
		g.timer = nil
	}
	deadline := g.until
	for cookie, s := range g.sessions {
		route, ok := g.route(s, now)
		if !ok {
			delete(g.sessions, cookie)
			continue
		}
		for _, until := range []time.Time{s.until, time.UnixMicro(route.Until)} {
			if until.Before(deadline) {
				deadline = until
			}
		}
	}
	for f, s := range g.running {
		route, ok := g.route(s, now)
		if !ok || route.Backend != f.endpoint || route.Revision != f.revision {
			f.abort()
			delete(g.running, f)
		}
	}
	if len(g.sessions) > 0 && deadline.After(now) {
		g.timer = time.AfterFunc(deadline.Sub(now), g.expire)
	}
}

func (g *gate) exchange(ctx context.Context, host, raw string) (string, time.Time, error) {
	t, err := previewaccess.VerifyTicket(raw, g.config.Key, g.now())
	if err != nil || t.Scope != g.config.Scope || t.Candidate.Host != host || t.Trust != g.config.Trust {
		return "", time.Time{}, previewaccess.ErrDenied
	}
	now := g.now()
	s := session{ticket: t, until: now.Add(time.UnixMicro(t.Expires).Sub(now))}
	g.mu.Lock()
	_, ok := g.route(s, now)
	g.mu.Unlock()
	if !ok {
		return "", time.Time{}, previewaccess.ErrDenied
	}
	if t.Kind == previewaccess.Member {
		if err := g.journal.ConsumePreview(ctx, t.Scope.Organization, t.ID, t.ExchangeBefore, now); err != nil {
			return "", time.Time{}, previewaccess.ErrDenied
		}
	}
	var secret [32]byte
	rand.Read(secret[:])
	cookie := base64.RawURLEncoding.EncodeToString(secret[:])
	g.mu.Lock()
	defer g.mu.Unlock()
	now = g.now()
	if _, ok := g.route(s, now); !ok || now.UnixMicro() >= t.ExchangeBefore || len(g.sessions) >= 4096 {
		return "", time.Time{}, previewaccess.ErrDenied
	}
	g.sessions[sha256.Sum256([]byte(cookie))] = s
	g.prune(now)
	return cookie, s.until, nil
}

func (g *gate) acquire(ctx context.Context, host, cookie string, client net.Conn) (*flow, func(), bool) {
	if len(cookie) != 43 {
		return nil, nil, false
	}
	id := sha256.Sum256([]byte(cookie))
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok || s.ticket.Candidate.Host != host || len(g.running) >= 1024 {
		return nil, nil, false
	}
	route, ok := g.route(s, g.now())
	if !ok {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(ctx)
	f := &flow{client: client, endpoint: route.Backend, revision: route.Revision, ctx: ctx, cancel: cancel}
	g.running[f] = s
	return f, func() {
		g.mu.Lock()
		delete(g.running, f)
		g.mu.Unlock()
		cancel()
	}, true
}

func allowedPeers(cfg Config) bool {
	return len(cfg.Peers)+len(cfg.PeerRanges) > 0 &&
		!slices.ContainsFunc(cfg.Peers, func(p netip.AddrPort) bool { return !runtime.EdgePeerAllowed([]netip.AddrPort{p}, nil, p) }) &&
		!slices.ContainsFunc(cfg.PeerRanges, func(r runtime.EdgePeerRange) bool { return !r.Valid() })
}
