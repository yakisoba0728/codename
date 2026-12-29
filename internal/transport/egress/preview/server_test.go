package preview

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

type testKey ed25519.PrivateKey

func (k testKey) PublicKey() [32]byte {
	return [32]byte(ed25519.PrivateKey(k).Public().(ed25519.PublicKey))
}
func (k testKey) Sign(raw []byte) ([]byte, error) {
	return ed25519.Sign(ed25519.PrivateKey(k), raw), nil
}

type memoryJournal struct {
	mu    sync.Mutex
	floor previewaccess.Floor
	spent map[work.ID]bool
}

func (j *memoryJournal) AdvancePreview(_ context.Context, _ work.ID, f previewaccess.Floor) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := f.Check(j.floor); err != nil {
		return err
	}
	j.floor = f
	return nil
}
func (j *memoryJournal) ConsumePreview(_ context.Context, _, id work.ID, _ int64, _ time.Time) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.spent[id] {
		return previewaccess.ErrDenied
	}
	j.spent[id] = true
	return nil
}

type fixture struct {
	srv    *Server
	ticket previewaccess.Ticket
	state  previewaccess.State
	key    testKey
	now    atomic.Int64
}

func newFixture(t *testing.T, kind string) *fixture {
	t.Helper()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	scope := previewaccess.Scope{Installation: work.ID{1}, Organization: work.ID{2}, Group: work.ID{3}, Agent: work.ID{4}, Enrollment: 1, Zone: "preview.example.test"}
	c := previewaccess.Candidate{Project: work.ID{5}, Environment: work.ID{6}, Application: work.ID{7}, Number: 17, Generation: 3, Head: strings.Repeat("a", 40), Host: "pr-17-web-preview." + scope.Zone, Expires: now.Add(24 * time.Hour).UnixMicro()}
	ticket := previewaccess.Ticket{Scope: scope, Candidate: c, Trust: 2, ID: work.ID{8}, Subject: work.ID{9}, Kind: kind, Issued: now.UnixMicro(), ExchangeBefore: now.Add(time.Minute).UnixMicro(), Expires: now.Add(3 * time.Minute).UnixMicro()}
	if kind == previewaccess.Share {
		ticket.Subject = work.ID{}
		ticket.ExchangeBefore = ticket.Expires
	}
	route := previewaccess.Route{Candidate: c, Revision: work.ID{10}, Backend: netip.MustParseAddrPort("10.1.2.3:21000"), Until: c.Expires, Active: []work.ID{ticket.ID}}
	state := previewaccess.State{Scope: scope, Trust: ticket.Trust, Issued: ticket.Issued, Sequence: 2, Revoked: []work.ID{{11}}, Routes: []previewaccess.Route{route}}
	cfg := Config{Scope: scope, Trust: state.Trust, Key: pub, Listener: netip.MustParseAddrPort("127.0.0.1:17272"), StateFile: filepath.Join(t.TempDir(), previewaccess.StateFilename), Peers: []netip.AddrPort{route.Backend}}
	cfg.Journal = &memoryJournal{spent: make(map[work.ID]bool)}
	srv, err := New(cfg, func([]string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.gate.close)
	f := &fixture{srv: srv, ticket: ticket, state: state, key: testKey(private)}
	f.now.Store(now.UnixMicro())
	srv.gate.now = func() time.Time { return time.UnixMicro(f.now.Load()) }
	f.publish(t)
	return f
}

func (f *fixture) publish(t *testing.T) {
	t.Helper()
	if err := f.update(t); err != nil {
		t.Fatal(err)
	}
}
func (f *fixture) update(t *testing.T) error {
	t.Helper()
	encoded, err := previewaccess.SignState(f.state, f.key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.srv.gate.config.StateFile, []byte(encoded), 0o600); err != nil {
		t.Fatal(err)
	}
	return f.srv.refresh(t.Context())
}
func (f *fixture) request(t *testing.T, method, path string) *http.Request {
	t.Helper()
	body := ""
	if method == http.MethodPost {
		var err error
		body, err = previewaccess.SignTicket(f.ticket, f.key)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	r.Host = f.ticket.Candidate.Host
	r.RemoteAddr = "127.0.0.1:1456"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("Origin", "https://"+r.Host)
	r.Header.Set("Content-Type", "application/octet-stream")
	return r
}
func (f *fixture) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.srv.ServeHTTP(w, r)
	return w
}
func (f *fixture) exchange(t *testing.T) *http.Cookie {
	t.Helper()
	w := f.do(f.request(t, http.MethodPost, previewaccess.ExchangePath))
	cookies := w.Result().Cookies()
	if w.Code != http.StatusNoContent || len(cookies) != 1 {
		t.Fatalf("exchange returned %d", w.Code)
	}
	c := cookies[0]
	if c.Name != previewaccess.Cookie || c.Domain != "" || c.Path != "/" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Expires.UnixMicro() != f.ticket.Expires {
		t.Fatal("wrong cookie binding")
	}
	return c
}
func (f *fixture) denied(t *testing.T, r *http.Request) {
	t.Helper()
	w := f.do(r)
	if w.Code != http.StatusForbidden || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected lock, got %d", w.Code)
	}
}

func TestExchangeIsHostBoundAndSingleUse(t *testing.T) {
	f := newFixture(t, previewaccess.Member)
	page := f.do(f.request(t, http.MethodGet, previewaccess.ExchangePath))
	if page.Code != http.StatusOK || !strings.Contains(page.Header().Get("Content-Security-Policy"), "sha256-") || !strings.Contains(page.Body.String(), "history.replaceState") {
		t.Fatal("unprotected exchange page")
	}
	for _, mutate := range []func(*http.Request){
		func(r *http.Request) {
			r.Host = "pr-18-web-preview." + f.ticket.Scope.Zone
			r.Header.Set("Origin", "https://"+r.Host)
		},
		func(r *http.Request) { r.RemoteAddr = "10.0.0.8:8090" }, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "http") },
		func(r *http.Request) { r.Header.Del("Origin") }, func(r *http.Request) { r.Header.Add("Origin", "https://example.test") },
		func(r *http.Request) { r.Header.Set("Origin", "https://example.test") }, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		func(r *http.Request) { r.URL.RawQuery = "item=value" }, func(r *http.Request) { r.URL.RawPath = "/%2ewell-known/codename/preview/exchange" },
		func(r *http.Request) { r.Header.Set("Service-Worker", "script") }, func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("invalid")) },
	} {
		r := f.request(t, http.MethodPost, previewaccess.ExchangePath)
		mutate(r)
		f.denied(t, r)
	}
	cookie := f.exchange(t)
	f.denied(t, f.request(t, http.MethodPost, previewaccess.ExchangePath))
	f.denied(t, f.request(t, http.MethodGet, "/"))
	r := f.request(t, http.MethodGet, "/")
	r.AddCookie(cookie)
	r.AddCookie(cookie)
	f.denied(t, r)
	r = f.request(t, http.MethodGet, "/")
	r.AddCookie(cookie)
	r.Host = "pr-18-web-preview." + f.ticket.Scope.Zone
	r.Header.Set("Origin", "https://"+r.Host)
	f.denied(t, r)
}

func TestExchangeStripsCredentialsAndBindsBackend(t *testing.T) {
	f := newFixture(t, previewaccess.Share)
	cookie := f.exchange(t)
	if cookie.Value == f.exchange(t).Value {
		t.Fatal("shared browser sessions")
	}
	peer := f.state.Routes[0].Backend
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Host != f.ticket.Candidate.Host || r.URL.RequestURI() != "/page?mode=dark" {
			t.Error("wrong origin or path")
		}
		for _, name := range []string{"Cookie", "Authorization", "X-Forwarded-Host", "X-Forwarded-Proto", "Codename-Step-Up", "Referer", "Forwarded", "X-Codename-CSRF", "X-CSRF-Token", "X-XSRF-Token", "Proxy-Authorization"} {
			if len(r.Header.Values(name)) != 0 {
				t.Errorf("upstream received %s", name)
			}
		}
		w.Header().Set("Set-Cookie", "other=value")
		w.Header().Set("Service-Worker-Allowed", "/")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	f.srv.dial = func(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
		if addr != peer {
			return nil, errors.New("unapproved peer")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	r := f.request(t, http.MethodGet, "/page?mode=dark")
	r.AddCookie(cookie)
	r.AddCookie(&http.Cookie{Name: "management", Value: "private"})
	for _, h := range []string{"Authorization", "Codename-Step-Up", "X-Forwarded-Host", "Referer", "Forwarded", "X-Codename-CSRF", "X-CSRF-Token", "X-XSRF-Token", "Proxy-Authorization"} {
		r.Header.Set(h, "hidden")
	}
	w := f.do(r)
	if w.Code != http.StatusOK || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Service-Worker-Allowed") != "" {
		t.Fatalf("unexpected response %d", w.Code)
	}
	f.state.Sequence++
	f.state.Revoked = []work.ID{f.ticket.ID, {11}}
	f.state.Routes = nil
	f.publish(t)
	f.denied(t, r)
	f.denied(t, f.request(t, http.MethodPost, previewaccess.ExchangePath))
	if calls.Load() != 1 || len(f.srv.gate.hosts()) != 0 {
		t.Fatal("revocation failed")
	}
}

func TestPreviewFirstExchangeAndClockSkew(t *testing.T) {
	t.Run("locked until publication", func(t *testing.T) {
		f := newFixture(t, previewaccess.Member)
		f.state.Routes[0].Active = nil
		f.state.Issued = f.now.Add(1)
		f.publish(t)
		hosts := f.srv.gate.hosts()
		if len(hosts) != 1 || hosts[0] != f.ticket.Candidate.Host {
			t.Fatal("locked exchange route missing")
		}
		f.denied(t, f.request(t, http.MethodPost, previewaccess.ExchangePath))
		f.denied(t, f.request(t, http.MethodGet, "/"))
		f.state.Routes[0].Active = []work.ID{f.ticket.ID}
		f.state.Issued = f.now.Add(1)
		signed, err := previewaccess.SignState(f.state, f.key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.srv.gate.config.StateFile, []byte(signed), 0o600); err != nil {
			t.Fatal(err)
		}
		f.exchange(t)
	})
	t.Run("earlier receipt deadline", func(t *testing.T) {
		f := newFixture(t, previewaccess.Share)
		f.state.Issued += 5 * time.Second.Microseconds()
		f.publish(t)
		f.exchange(t)
		f.now.Add(previewaccess.StateTTL.Microseconds())
		f.srv.gate.expire()
		if !errors.Is(f.update(t), previewaccess.ErrStale) || len(f.srv.gate.hosts()) != 0 {
			t.Fatal("file poll renewed expired receipt")
		}
		f.denied(t, f.request(t, http.MethodPost, previewaccess.ExchangePath))
	})
}

func TestPreviewStateFences(t *testing.T) {
	f := newFixture(t, previewaccess.Share)
	f.exchange(t)
	f.state.Sequence--
	if !errors.Is(f.update(t), previewaccess.ErrStale) || len(f.srv.gate.hosts()) != 1 {
		t.Fatal("old state replaced newer state")
	}
	f.state.Sequence++
	f.state.Revoked = []work.ID{{12}}
	if !errors.Is(f.update(t), previewaccess.ErrConflict) || len(f.srv.gate.hosts()) != 0 {
		t.Fatal("conflict did not lock")
	}
	f.state.Sequence++
	f.state.Routes[0].Backend = netip.MustParseAddrPort("10.3.4.5:1234")
	if !errors.Is(f.update(t), previewaccess.ErrDenied) || len(f.srv.gate.hosts()) != 0 {
		t.Fatal("unprovisioned peer")
	}
	f.state.Routes[0].Backend = f.srv.gate.config.Peers[0]
	f.publish(t)
	if err := os.Chmod(f.srv.gate.config.StateFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.srv.refresh(t.Context()); err == nil || len(f.srv.gate.hosts()) != 0 {
		t.Fatal("unsafe state file")
	}
}

func TestLivePreviewStreams(t *testing.T) {
	for _, upgrade := range []bool{true, false} {
		for _, stop := range []string{"revoked", "disconnected", "generation", "trust", "expired"} {
			t.Run(fmt.Sprintf("websocket=%t/%s", upgrade, stop), func(t *testing.T) { checkStream(t, upgrade, stop) })
		}
	}
}

func checkStream(t *testing.T, upgrade bool, stop string) {
	t.Helper()
	f := newFixture(t, previewaccess.Member)
	cookie := f.exchange(t)
	proxy := httptest.NewUnstartedServer(f.srv)
	proxy.Config.ConnContext = bindClient
	proxy.Start()
	defer proxy.Close()
	backend, upstream := net.Pipe()
	defer func() { _ = backend.Close(); _ = upstream.Close() }()
	f.srv.dial = func(context.Context, netip.AddrPort) (net.Conn, error) { return upstream, nil }
	client, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", proxy.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	for _, c := range []net.Conn{client, backend} {
		if err := c.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	input := startPreviewStream(t, client, backend, f.ticket.Candidate.Host, cookie, upgrade)
	f.verifyBidirectionalStream(t, client, backend, input, upgrade)
	f.invalidateStream(t, stop)
	var payload [1]byte
	for _, source := range []io.Reader{input, backend} {
		n, err := source.Read(payload[:])
		if n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stream left open: n=%d err=%v", n, err)
		}
	}
	r := f.request(t, http.MethodGet, "/stream")
	if upgrade {
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("Upgrade", "websocket")
	}
	r.AddCookie(cookie)
	f.denied(t, r)
}

func startPreviewStream(t *testing.T, client, backend net.Conn, host string, cookie *http.Cookie, upgrade bool) io.Reader {
	t.Helper()
	change := ""
	if upgrade {
		change = "Connection: Upgrade\r\nUpgrade: websocket\r\n"
	}
	if _, err := fmt.Fprintf(client, "GET /stream HTTP/1.1\r\nHost: %s\r\nX-Forwarded-Proto: https\r\nCookie: %s=%s\r\n%s\r\n", host, cookie.Name, cookie.Value, change); err != nil {
		t.Fatal(err)
	}
	request, err := http.ReadRequest(bufio.NewReader(backend))
	if err != nil || request.Header.Get("Cookie") != "" {
		t.Fatalf("backend request: %v", err)
	}
	if upgrade {
		_, err = io.WriteString(backend, "HTTP/1.1 101 Switching Protocols\r\n"+change+"\r\n")
	} else {
		_, err = io.WriteString(backend, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n")
	}
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(client)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if upgrade && resp.StatusCode != 101 || !upgrade && resp.StatusCode != 200 {
		t.Fatalf("stream status %d", resp.StatusCode)
	}

	if upgrade {
		return reader
	}
	return resp.Body
}
func (f *fixture) verifyBidirectionalStream(t *testing.T, client, backend net.Conn, input io.Reader, upgrade bool) {
	t.Helper()
	// Two renewals carry the stream beyond the member exchange window.
	for range 2 {
		f.state.Issued = f.now.Add((45 * time.Second).Microseconds())
		f.publish(t)
	}
	if _, err := io.WriteString(backend, "a"); err != nil {
		t.Fatal(err)
	}
	var payload [1]byte
	if _, err := io.ReadFull(input, payload[:]); err != nil || payload[0] != 'a' {
		t.Fatalf("live data: %v", err)
	}
	if upgrade {
		if _, err := io.WriteString(client, "b"); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(backend, payload[:]); err != nil || payload[0] != 'b' {
			t.Fatalf("return data: %v", err)
		}
	}
}
func (f *fixture) invalidateStream(t *testing.T, stop string) {
	t.Helper()
	switch stop {
	case "revoked":
		f.state.Sequence++
		f.state.Revoked = []work.ID{f.ticket.ID, {11}}
		f.state.Routes = nil
		f.publish(t)
	case "disconnected":
		f.now.Add(time.Minute.Microseconds())
		f.srv.gate.expire()
	case "generation":
		f.state.Routes[0].Candidate.Generation++
		f.publish(t)
	case "trust":
		f.state.Trust++
		if !errors.Is(f.update(t), previewaccess.ErrDenied) {
			t.Fatal("old runtime survived recovery")
		}
	case "expired":
		f.state.Issued = f.now.Add((45 * time.Second).Microseconds())
		f.publish(t)
		f.now.Store(f.ticket.Expires)
		f.srv.gate.expire()
	}
}
