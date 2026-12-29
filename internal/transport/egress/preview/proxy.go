package preview

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

type dialPeer func(context.Context, netip.AddrPort) (net.Conn, error)

func privateDial(ctx context.Context, peer netip.AddrPort) (net.Conn, error) {
	return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", peer.String())
}

// A single transport owns both directions of exactly one verified request.
// A WebSocket may outlive net/http's tracking, so retain both sockets here.
type flow struct {
	endpoint         netip.AddrPort
	revision         work.ID
	ctx              context.Context
	cancel           context.CancelFunc
	mu               sync.Mutex
	client, upstream net.Conn
	stopped          bool
}

func (f *flow) abort() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	f.cancel()
	if f.client != nil {
		_ = f.client.Close()
	}
	if f.upstream != nil {
		_ = f.upstream.Close()
	}
}

// A detached transport dial must still end when this verified flow is closed.
func (f *flow) cancelOnClose(cancel context.CancelFunc) func() bool {
	return context.AfterFunc(f.ctx, cancel)
}

func (f *flow) connect(dial dialPeer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != f.endpoint.String() || f.ctx.Err() != nil {
			return nil, previewaccess.ErrDenied
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := f.cancelOnClose(cancel)
		defer stop()
		upstream, err := dial(ctx, f.endpoint)
		if err != nil {
			return nil, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.stopped || f.ctx.Err() != nil || f.upstream != nil {
			_ = upstream.Close()
			return nil, previewaccess.ErrDenied
		}
		f.upstream = upstream
		return upstream, nil
	}
}

func scrubRequest(h http.Header) {
	for name := range h {
		key := strings.ToLower(name)
		switch key {
		case "cookie", "cookie2", "authorization", "proxy-authorization", "referer", "forwarded", "x-real-ip",
			"x-csrf-token", "x-xsrf-token", "x-original-url", "x-rewrite-url", "x-forwarded-client-cert", "x-auth-request-access-token":
			delete(h, name)
		default:
			if strings.HasPrefix(key, "x-forwarded-") || strings.HasPrefix(key, "codename-") || strings.HasPrefix(key, "x-codename-") {
				delete(h, name)
			}
		}
	}
}

func scrubResponse(res *http.Response) error {
	for _, name := range []string{"Set-Cookie", "Set-Cookie2", "WWW-Authenticate", "Proxy-Authenticate", "Service-Worker-Allowed", "Clear-Site-Data"} {
		res.Header.Del(name)
	}
	res.Header.Set("Cache-Control", "private, no-store")
	res.Header.Set("Referrer-Policy", "no-referrer")
	res.Header.Del("Trailer")
	res.Trailer = nil
	return nil
}

func (f *flow) serve(w http.ResponseWriter, r *http.Request, dial dialPeer) {
	tr := &http.Transport{
		DialContext: f.connect(dial), DisableKeepAlives: true, DisableCompression: true,
		ResponseHeaderTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10,
	}
	defer tr.CloseIdleConnections()
	proxy := httputil.ReverseProxy{
		Transport: tr, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0),
		Rewrite: func(p *httputil.ProxyRequest) {
			// No request header, URL component or redirect chooses a destination.
			p.SetURL(&url.URL{Scheme: "http", Host: f.endpoint.String()})
			p.Out.Host = p.In.Host
			p.Out.Trailer = nil
			scrubRequest(p.Out.Header)
		},
		ModifyResponse: scrubResponse,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Preview unavailable", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r.WithContext(f.ctx))
}
