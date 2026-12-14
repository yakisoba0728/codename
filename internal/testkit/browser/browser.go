//go:build integration

// Package browser drives a headless Chromium-family browser over the DevTools protocol for the web UI browser tests
// (ruling web-ui-v02 R-6 5 to 7, 06 UI-12). It speaks the protocol over the two pipes of --remote-debugging-pipe, so
// the browser opens no debugging port, and uses only the standard library: no driver package and no browser download.
//
// The browser is the one CODENAME_TEST_BROWSER names: the absolute path of a native Chrome or Chromium executable in a
// directory only root or the current user can write (the fixed execution boundary refuses wrapper scripts such as
// /usr/bin/google-chrome; on Debian and Ubuntu the native file is /opt/google/chrome/chrome). Tests skip without it.
//
// Every page records what the tests assert on: each request with the headers the browser actually sent and the
// answer it got, Content Security Policy and Trusted Types violations, uncaught exceptions and console errors, and
// calls of the page-level canary a payload would make if it ever ran.
package browser

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/execargv"
)

// Toggle names the browser executable; tests that need a browser skip without it.
const Toggle = "CODENAME_TEST_BROWSER"

// commandTimeout bounds one protocol command; a page load or a wait has its own deadline.
const commandTimeout = 30 * time.Second

// Options configures a browser run.
type Options struct {
	// Trusted are the self-signed certificates whose certificate errors the browser ignores, by public key, as the
	// test servers' own TLS identities. No other certificate error is ignored.
	Trusted []*x509.Certificate
}

// Browser is one headless browser process.
type Browser struct {
	t       testing.TB
	write   *os.File
	output  *tail
	exited  chan struct{}
	mu      sync.Mutex
	next    int64
	pending map[int64]chan message
	pages   map[string]*Page
	closing bool
}

type message struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *protocolError  `json:"error,omitempty"`
}

type protocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *protocolError) Error() string {
	return fmt.Sprintf("devtools error %d: %s", e.Code, e.Message)
}

// Executable returns the browser CODENAME_TEST_BROWSER names, or skips the test.
func Executable(t testing.TB) string {
	t.Helper()
	path := os.Getenv(Toggle)
	if path == "" {
		t.Skipf("%s=<absolute path of a native Chrome or Chromium executable>", Toggle)
	}
	return path
}

// Launch starts a headless browser for the test and stops it when the test ends.
func Launch(t testing.TB, executable string, options Options) *Browser {
	t.Helper()
	profile, err := os.MkdirTemp("", "cn-browser-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(profile) })
	if err := os.Chmod(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	profile, err = filepath.EvalSymlinks(profile)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(options.Trusted))
	for _, certificate := range options.Trusted {
		sum := sha256.Sum256(certificate.RawSubjectPublicKeyInfo)
		keys = append(keys, base64.StdEncoding.EncodeToString(sum[:]))
	}
	args := []string{
		"--headless", "--remote-debugging-pipe", "--user-data-dir=" + profile,
		// The run loads only the test's own pages; the sandbox needs privileges CI runners do not grant.
		"--no-sandbox",
		"--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--disable-component-update",
		"--disable-default-apps", "--disable-extensions", "--disable-sync", "--disable-client-side-phishing-detection",
		"--disable-features=Translate,MediaRouter,OptimizationHints,AutofillServerCommunication",
		"--metrics-recording-only", "--password-store=basic", "--use-mock-keychain", "--mute-audio",
		"--lang=en-US", "--accept-lang=en-US", "--window-size=1280,900",
	}
	if len(keys) > 0 {
		args = append(args, "--ignore-certificate-errors-spki-list="+strings.Join(keys, ","))
	}
	args = append(args, "about:blank")
	commandsRead, commandsWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	repliesRead, repliesWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	b := &Browser{t: t, write: commandsWrite, output: &tail{limit: 64 << 10}, exited: make(chan struct{}),
		pending: map[int64]chan message{}, pages: map[string]*Page{}}
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	_, wait, err := execargv.StartFixtureBrowser(ctx, executable, profile, args, commandsRead, repliesWrite, b.output)
	_ = commandsRead.Close()
	_ = repliesWrite.Close()
	if err != nil {
		cancel()
		t.Fatalf("start browser %s: %v", executable, err)
	}
	go func() {
		// The exit status of a browser closed on purpose carries nothing; a crash shows in the replies it stops sending.
		_ = wait()
		close(b.exited)
	}()
	go b.read(repliesRead)
	t.Cleanup(func() {
		b.mu.Lock()
		b.closing = true
		b.mu.Unlock()
		_ = b.call(context.Background(), "", "Browser.close", nil, nil)
		select {
		case <-b.exited:
		case <-time.After(10 * time.Second):
			cancel()
			<-b.exited
		}
		cancel()
		_ = commandsWrite.Close()
		_ = repliesRead.Close()
	})
	var version struct{ Product string }
	if err := b.call(t.Context(), "", "Browser.getVersion", nil, &version); err != nil {
		t.Fatalf("browser did not answer: %v\n%s", err, b.output.String())
	}
	t.Logf("browser: %s", version.Product)
	return b
}

// Output is the tail of the browser's own diagnostics, for failure messages.
func (b *Browser) Output() string { return b.output.String() }

func (b *Browser) read(replies io.Reader) {
	reader := bufio.NewReaderSize(replies, 1<<20)
	for {
		line, err := reader.ReadBytes(0)
		if err != nil {
			b.mu.Lock()
			for id, waiter := range b.pending {
				close(waiter)
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		var m message
		if json.Unmarshal(line[:len(line)-1], &m) != nil {
			continue
		}
		if m.ID != 0 {
			b.mu.Lock()
			waiter, ok := b.pending[m.ID]
			delete(b.pending, m.ID)
			b.mu.Unlock()
			if ok {
				waiter <- m
			}
			continue
		}
		b.mu.Lock()
		page := b.pages[m.SessionID]
		b.mu.Unlock()
		if page != nil {
			page.event(m.Method, m.Params)
		}
	}
}

// call sends one command to the browser (session "") or to a page session and decodes its result into result.
func (b *Browser) call(ctx context.Context, session, method string, params, result any) error {
	waiter := make(chan message, 1)
	b.mu.Lock()
	b.next++
	id := b.next
	b.pending[id] = waiter
	b.mu.Unlock()
	encoded, err := json.Marshal(struct {
		ID        int64  `json:"id"`
		Method    string `json:"method"`
		Params    any    `json:"params,omitempty"`
		SessionID string `json:"sessionId,omitempty"`
	}{id, method, params, session})
	if err != nil {
		return err
	}
	b.mu.Lock()
	_, err = b.write.Write(append(encoded, 0))
	b.mu.Unlock()
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	select {
	case m, ok := <-waiter:
		if !ok {
			return fmt.Errorf("%s: the browser closed the protocol pipe", method)
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %w", method, m.Error)
		}
		if result != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return fmt.Errorf("%s: %w", method, ctx.Err())
	case <-b.exited:
		return fmt.Errorf("%s: the browser exited", method)
	}
}

// Context is an isolated browser profile: its own cookie jar, cache and storage, like a separate user.
type Context struct {
	b  *Browser
	id string
}

// NewContext opens an isolated browser context that is disposed of when the test ends.
func (b *Browser) NewContext(t testing.TB) *Context {
	t.Helper()
	var created struct{ BrowserContextID string }
	if err := b.call(t.Context(), "", "Target.createBrowserContext", map[string]any{"disposeOnDetach": true}, &created); err != nil {
		t.Fatal(err)
	}
	c := &Context{b: b, id: created.BrowserContextID}
	t.Cleanup(func() {
		b.mu.Lock()
		closing := b.closing
		b.mu.Unlock()
		if !closing {
			_ = b.call(context.Background(), "", "Target.disposeBrowserContext", map[string]any{"browserContextId": c.id}, nil)
		}
	})
	return c
}

// Cookie is a cookie of the context's jar as the browser keeps it.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Secure   bool   `json:"secure"`
	HTTPOnly bool   `json:"httpOnly"`
	SameSite string `json:"sameSite"`
	Session  bool   `json:"session"`
}

// Cookies returns every cookie in the context's jar, HttpOnly ones included.
func (c *Context) Cookies(t testing.TB) []Cookie {
	t.Helper()
	var reply struct{ Cookies []Cookie }
	if err := c.b.call(t.Context(), "", "Storage.getCookies", map[string]any{"browserContextId": c.id}, &reply); err != nil {
		t.Fatal(err)
	}
	return reply.Cookies
}

// tail keeps the last bytes written to it.
type tail struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (w *tail) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.data = append(w.data, p...)
	if excess := len(w.data) - w.limit; excess > 0 {
		w.data = append([]byte(nil), w.data[excess:]...)
	}
	return len(p), nil
}

func (w *tail) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(bytes.ToValidUTF8(w.data, []byte("?")))
}
