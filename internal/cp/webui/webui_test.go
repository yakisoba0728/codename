package webui

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func notFound() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
}

func newHandlers(t *testing.T) *Handlers {
	t.Helper()
	h, err := New(notFound())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(h http.HandlerFunc, target string) *httptest.ResponseRecorder {
	return getEncoded(h, target, "")
}

func getEncoded(h http.HandlerFunc, target, acceptEncoding string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	h(rec, req)
	return rec
}

// The embedded files are exactly the ones dist.sha256 lists (R-11).
func TestEmbeddedBundleMatchesHashList(t *testing.T) {
	want := map[string]string{}
	var listed []string
	scanner := bufio.NewScanner(strings.NewReader(embeddedHashes))
	for scanner.Scan() {
		sum, name, ok := strings.Cut(scanner.Text(), "  ")
		if !ok || len(sum) != 64 || name == "" {
			t.Fatalf("malformed dist.sha256 line %q", scanner.Text())
		}
		want[name] = sum
		listed = append(listed, name)
	}
	got := map[string]string{}
	err := fs.WalkDir(embedded, "dist", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := embedded.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		got[strings.TrimPrefix(name, "dist/")] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no embedded files")
	}
	var names []string
	for name := range got {
		names = append(names, name)
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if got[name] != want[name] {
			t.Errorf("%s: embedded %q, dist.sha256 %q; run `make web-dist`", name, got[name], want[name])
		}
	}
	if !sort.StringsAreSorted(listed) {
		t.Error("dist.sha256 is not sorted")
	}
}

var nonceInCSP = regexp.MustCompile(`script-src 'nonce-([^']+)' 'strict-dynamic'`)

func TestIndexNonceIsFreshAndLargeEnough(t *testing.T) {
	h := newHandlers(t)
	seen := map[string]bool{}
	for range 50 {
		rec := get(h.Index, "/")
		m := nonceInCSP.FindStringSubmatch(rec.Header().Get("Content-Security-Policy"))
		if m == nil {
			t.Fatalf("no script nonce in %q", rec.Header().Get("Content-Security-Policy"))
		}
		raw, err := base64.RawStdEncoding.DecodeString(m[1])
		if err != nil || len(raw) < 16 {
			t.Fatalf("nonce %q: %d bytes, err %v; need base64 of at least 128 bits", m[1], len(raw), err)
		}
		if seen[m[1]] {
			t.Fatalf("nonce %q repeated", m[1])
		}
		seen[m[1]] = true
	}
}

func TestIndexHeaders(t *testing.T) {
	rec := get(newHandlers(t).Index, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	nonce := nonceInCSP.FindStringSubmatch(rec.Header().Get("Content-Security-Policy"))[1]
	wantCSP := "default-src 'none'; script-src 'nonce-" + nonce + "' 'strict-dynamic'; style-src 'self' 'nonce-" + nonce + "'; " +
		"img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; " +
		"object-src 'none'; require-trusted-types-for 'script'"
	for name, want := range map[string]string{
		"Content-Security-Policy":      wantCSP,
		"Cache-Control":                "no-store",
		"Content-Type":                 "text/html; charset=utf-8",
		"X-Frame-Options":              "DENY",
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "no-referrer",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

var scriptTag = regexp.MustCompile(`<script\b[^>]*>`)

// Every script in the served page loads by src and carries this response's nonce;
// there is no inline script, and no other inline code.
func TestIndexScriptsCarryTheNonce(t *testing.T) {
	rec := get(newHandlers(t).Index, "/")
	nonce := nonceInCSP.FindStringSubmatch(rec.Header().Get("Content-Security-Policy"))[1]
	page := rec.Body.String()
	tags := scriptTag.FindAllString(page, -1)
	if len(tags) == 0 {
		t.Fatal("no script tag")
	}
	for _, tag := range tags {
		if !strings.Contains(tag, ` nonce="`+nonce+`"`) || !strings.Contains(tag, ` src="/assets/`) {
			t.Errorf("script tag %q lacks the nonce or src", tag)
		}
	}
	if n := strings.Count(page, "<script"); n != len(tags) {
		t.Errorf("%d <script> openings, %d complete tags", n, len(tags))
	}
	// Nothing between <script ...> and </script> (inline code), no event handler, no style attribute or element.
	if regexp.MustCompile(`<script\b[^>]*>[^<]`).MatchString(page) {
		t.Error("inline script body")
	}
	for _, banned := range []string{" onload=", " onclick=", " onerror=", " style=", "<style", "javascript:"} {
		if strings.Contains(page, banned) {
			t.Errorf("page contains %q", banned)
		}
	}
	if strings.Count(page, nonce) != len(tags) {
		t.Errorf("nonce appears %d times, want once per script (%d)", strings.Count(page, nonce), len(tags))
	}
}

func TestAssetServing(t *testing.T) {
	h := newHandlers(t)
	cases := map[string]string{
		".js":    "text/javascript; charset=utf-8",
		".css":   "text/css; charset=utf-8",
		".woff2": "font/woff2",
		".txt":   "text/plain; charset=utf-8",
	}
	seen := map[string]bool{}
	for name, file := range h.assets {
		want := cases[name[strings.LastIndex(name, "."):]]
		if seen[want] {
			continue
		}
		seen[want] = true
		rec := get(h.Asset, name)
		if rec.Code != http.StatusOK || rec.Body.Len() != len(file.body) {
			t.Fatalf("%s: status %d, %d bytes", name, rec.Code, rec.Body.Len())
		}
		for header, value := range map[string]string{
			"Content-Type":                 want,
			"Cache-Control":                "public, max-age=31536000, immutable",
			"X-Content-Type-Options":       "nosniff",
			"X-Frame-Options":              "DENY",
			"Cross-Origin-Resource-Policy": "same-origin",
			"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
		} {
			if got := rec.Header().Get(header); got != value {
				t.Errorf("%s %s = %q, want %q", name, header, got, value)
			}
		}
	}
	if len(seen) != len(cases) {
		t.Errorf("bundle holds content types %v, expected one of each %v", seen, cases)
	}
}

func TestUnknownAndTraversalPathsAreNotFound(t *testing.T) {
	h := newHandlers(t)
	var real string
	for name := range h.assets {
		real = name
		break
	}
	for _, target := range []string{
		"/assets/",
		"/assets",
		"/assets/missing.js",
		"/assets/../index.html",
		"/assets/..%2findex.html",
		"/assets/%2e%2e/index.html",
		"/assets/..%5cindex.html",
		"/assets//" + strings.TrimPrefix(real, "/assets/"),
		"/assets/./" + strings.TrimPrefix(real, "/assets/"),
		real + "/",
		real + "%00",
		"/index.html",
		"/dist/index.html",
		"/assets/../../../../etc/passwd",
		"/assets/index.html",
		"/dist.sha256",
		"/assets/" + strings.ToUpper(strings.TrimPrefix(real, "/assets/")),
	} {
		rec := get(h.Asset, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", target, rec.Code)
		}
		if rec.Header().Get("Cache-Control") != "" {
			t.Errorf("%s: a miss must not be cacheable as an asset", target)
		}
	}
}

func TestBuildRejectsUnsafeIndex(t *testing.T) {
	for name, html := range map[string]string{
		"inline script":   `<html><script>alert(1)</script></html>`,
		"preset nonce":    `<script nonce="x" src="/assets/a.js"></script>`,
		"no script":       `<html></html>`,
		"unterminated":    `<script src="/assets/a.js"`,
		"inline module":   `<script type="module">import "/assets/a.js"</script>`,
		"unknown content": "",
	} {
		fsys := fstest.MapFS{"dist/index.html": {Data: []byte(html)}, "dist/assets/a.js": {Data: []byte("1")}}
		if name == "unknown content" {
			fsys = fstest.MapFS{"dist/index.html": {Data: []byte(`<script src="/assets/a.js"></script>`)}, "dist/assets/a.exe": {Data: []byte("1")}}
		}
		if _, err := newFrom(fsys, "dist", notFound()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	good := fstest.MapFS{"dist/index.html": {Data: []byte(`<script type="module" src="/assets/a.js"></script>`)}, "dist/assets/a.js": {Data: []byte("1")}}
	if _, err := newFrom(good, "dist", notFound()); err != nil {
		t.Errorf("rejected a good bundle: %v", err)
	}
	outside := fstest.MapFS{"dist/index.html": good["dist/index.html"], "dist/other.js": {Data: []byte("1")}}
	if _, err := newFrom(outside, "dist", notFound()); err == nil {
		t.Error("accepted a file outside assets/")
	}
}

// Text assets go out gzip-compressed to clients that accept it, byte-identical
// once decoded; everything else is exactly the identity response.
func TestAssetContentEncoding(t *testing.T) {
	h := newHandlers(t)
	for _, accept := range []string{"gzip", "GZIP", "br, gzip;q=0.5", "*", "identity, *;q=0.1", "gzip;q=0, *", "gzip;foo=1;q=0.5", "gzip;foo=1", "*;foo=1;q=0.5"} {
		wantGzip := accept != "gzip;q=0, *"
		t.Run("accept="+accept, func(t *testing.T) {
			for name, file := range h.assets {
				compressed := compressible[name[strings.LastIndex(name, "."):]]
				rec := getEncoded(h.Asset, name, accept)
				if compressed && wantGzip {
					assertGzipResponse(t, name, rec, file.body)
					continue
				}
				assertIdentityResponse(t, name, rec, file.body, compressed)
			}
		})
	}
	for _, accept := range []string{"", "identity", "gzip;q=0", "gzip; q=0.0", "gzip;q=0.000", "GZIP;Q=0", "gzip;foo=1;q=0", "gzip; foo=1 ; q=0.0", "*;foo=1;q=0", "br", "deflate, br", "x-gzip"} {
		t.Run("identity accept="+accept, func(t *testing.T) {
			for name, file := range h.assets {
				assertIdentityResponse(t, name, getEncoded(h.Asset, name, accept), file.body, compressible[name[strings.LastIndex(name, "."):]])
			}
		})
	}
}

func assertGzipResponse(t *testing.T, name string, rec *httptest.ResponseRecorder, identity []byte) {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("%s: status %d, Content-Encoding %q, Vary %q", name, rec.Code, rec.Header().Get("Content-Encoding"), rec.Header().Get("Vary"))
		return
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(rec.Body.Len()) || rec.Body.Len() >= len(identity) {
		t.Errorf("%s: Content-Length %q for %d gzip bytes (identity %d)", name, got, rec.Body.Len(), len(identity))
	}
	zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	decoded, err := io.ReadAll(zr)
	if err != nil || !bytes.Equal(decoded, identity) {
		t.Errorf("%s: decoded body differs from the identity body (err %v)", name, err)
	}
	t.Logf("%s: identity %d bytes, gzip %d bytes", name, len(identity), rec.Body.Len())
}

func assertIdentityResponse(t *testing.T, name string, rec *httptest.ResponseRecorder, identity []byte, varies bool) {
	t.Helper()
	if rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), identity) ||
		rec.Header().Get("Content-Length") != strconv.Itoa(len(identity)) {
		t.Errorf("%s: identity response expected, got Content-Encoding %q, %d bytes, Content-Length %q",
			name, rec.Header().Get("Content-Encoding"), rec.Body.Len(), rec.Header().Get("Content-Length"))
	}
	if got := rec.Header().Get("Vary"); varies != (got == "Accept-Encoding") {
		t.Errorf("%s: Vary %q, want Accept-Encoding only on compressible assets", name, got)
	}
}

func TestIndexIsNeverCompressed(t *testing.T) {
	rec := getEncoded(newHandlers(t).Index, "/", "gzip")
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q", got)
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(rec.Body.Len()) {
		t.Errorf("Content-Length %q for %d bytes", got, rec.Body.Len())
	}
}

func BenchmarkNew(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		if _, err := New(notFound()); err != nil {
			b.Fatal(err)
		}
	}
}
