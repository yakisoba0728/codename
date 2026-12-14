package egress

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

func TestRegistryRedirectRequiresApprovedOriginAndRepository(t *testing.T) {
	const root = "https://registry.example:5050/v2/team/image/"
	origin, err := url.Parse(root)
	if err != nil {
		t.Fatal(err)
	}
	first, err := http.NewRequestWithContext(t.Context(), http.MethodGet, root+"manifests/fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	first.Header.Set("Authorization", "Bearer fixture")
	for _, test := range []struct {
		name, target string
		allowed      bool
	}{
		{"same-origin", root + "blobs/fixture", true},
		{"other-port", "https://registry.example:5051/v2/team/image/blobs/fixture", false},
		{"other-scheme", "http://registry.example:5050/v2/team/image/blobs/fixture", false},
		{"other-host", "https://other.example:5050/v2/team/image/blobs/fixture", false},
		{"other-repository", "https://registry.example:5050/v2/team/other/blobs/fixture", false},
		{"path-escape", root + "../other/blobs/fixture", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			next, err := http.NewRequestWithContext(t.Context(), http.MethodGet, test.target, nil)
			if err != nil {
				t.Fatal(err)
			}
			next.Header = first.Header.Clone()
			err = registryRedirect(*origin)(next, []*http.Request{first})
			if (err == nil) != test.allowed || (next.Header.Get("Authorization") != "") != test.allowed {
				t.Fatal("registry redirect authorization did not match its scope")
			}
		})
	}
}

func TestRegistryArchiveVerifiesTheSelectedPlatformDescriptor(t *testing.T) {
	const repository = "/v2/team/image/"
	config := []byte(`{"os":"linux"}`)
	configDigest := registryDigest(sha256.Sum256(config))
	manifest, err := json.Marshal(registryManifest{SchemaVersion: 2, MediaType: ociManifestType,
		Config: registryDescriptor{Digest: configDigest, Size: int64(len(config))}})
	if err != nil {
		t.Fatal(err)
	}
	digest := registryDigest(sha256.Sum256(manifest))
	selected := registryDescriptor{MediaType: ociManifestType, Digest: digest, Size: int64(len(manifest)),
		Platform: &registryPlatform{OS: "linux", Architecture: runtime.GOARCH}}
	for _, tc := range []struct {
		name   string
		change func(*registryDescriptor)
		want   error
	}{
		{name: "verified platform"},
		{"descriptor size mismatch", func(d *registryDescriptor) { d.Size++ }, errRegistryImage},
		{"descriptor media mismatch", func(d *registryDescriptor) { d.MediaType = dockerManifestType }, errRegistryImage},
		{"unsupported platform", func(d *registryDescriptor) {
			d.Platform = &registryPlatform{OS: "windows", Architecture: runtime.GOARCH}
		}, errRegistryImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := selected
			if tc.change != nil {
				tc.change(&candidate)
			}
			children := []registryDescriptor{{}, {MediaType: ociIndexType, Platform: selected.Platform}, candidate}
			index, err := json.Marshal(registryManifest{SchemaVersion: 2, MediaType: ociIndexType, Manifests: children})
			if err != nil {
				t.Fatal(err)
			}
			root := registryDigest(sha256.Sum256(index))
			server := registryArchiveServer(t, map[string]registryArchiveResponse{
				repository + "manifests/" + root:     {mediaType: ociIndexType, body: index},
				repository + "manifests/" + digest:   {mediaType: ociManifestType, body: manifest},
				repository + "blobs/" + configDigest: {mediaType: "application/octet-stream", body: config},
			})
			origin, err := url.Parse(server.URL + repository)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			archive := registryArchive{client: server.Client(), origin: *origin, authorization: []byte("Bearer fixture"),
				archive: tar.NewWriter(&output), remaining: 1024, written: make(map[string]int64)}
			if err := archive.write(t.Context(), "registry.example/team/image", root); !errors.Is(err, tc.want) {
				t.Fatalf("OCI archive error = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				return
			}
			assertRegistryArchiveContains(t, &output, configDigest, root, digest)
		})
	}
}

type registryArchiveResponse struct {
	mediaType string
	body      []byte
}

func registryArchiveServer(t *testing.T, files map[string]registryArchiveResponse) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		file, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", file.mediaType)
		_, _ = w.Write(file.body)
	}))
	t.Cleanup(server.Close)
	return server
}

func assertRegistryArchiveContains(t *testing.T, output io.Reader, digests ...string) {
	t.Helper()
	files := make(map[string]bool)
	archive := tar.NewReader(output)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name] = true
	}
	for _, digest := range digests {
		name := "blobs/sha256/" + strings.TrimPrefix(digest, "sha256:")
		if !files[name] {
			t.Errorf("missing verified archive entry %s", name)
		}
	}
	if !files["index.json"] || !files["oci-layout"] {
		t.Fatal("the downloaded archive lacks OCI layout metadata")
	}
}

func TestRegistryRedirectPreservesCredentialForApprovedRepository(t *testing.T) {
	const repository = "/v2/team/image/"
	mux := http.NewServeMux()
	mux.HandleFunc(repository+"manifests/fixture", redirectTo(repository+"blobs/fixture", http.StatusFound))
	mux.HandleFunc(repository+"blobs/fixture", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	origin, err := url.Parse(server.URL + repository)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	client.CheckRedirect = registryRedirect(*origin)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, origin.String()+"manifests/fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer fixture")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("approved registry redirect returned %d", response.StatusCode)
	}
}

func TestRegistryDownloadUsesApprovedDNS(t *testing.T) {
	var lookups, connections int
	client := &Client{
		lookup: func(_ context.Context, _, hostname string) ([]netip.Addr, error) {
			lookups++
			if hostname != "registry.example." {
				t.Errorf("unexpected lookup: %s", hostname)
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		dial: func(context.Context, string, string) (net.Conn, error) {
			connections++
			return nil, errors.New("unexpected connection")
		},
	}
	material := secretvalue.New([]byte("example-token"))
	defer material.Destroy()
	var archive bytes.Buffer
	err := client.WriteRegistryArchive(t.Context(), &archive, "registry.example/team/image@sha256:"+strings.Repeat("0", 64), material)
	if err == nil || lookups != 1 || connections != 0 || archive.Len() != 0 {
		t.Fatalf("download did not apply the approved DNS policy: lookups=%d connections=%d", lookups, connections)
	}
}

func TestRegistryRetriesTemporaryResponseBeforeReadingBody(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status, calls int
		retryAfter    string
		want          error
	}{
		{"recovers", 503, 2, "", nil},
		{"unavailable", 502, 2, "", errcode.PROVIDER002},
		{"rate limited", 429, 1, "60", errcode.PROVIDER002},
		{"denied", 403, 1, "", errRegistryImage},
		{"not found", 404, 1, "", errRegistryImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 2 && tc.want == nil {
					w.WriteHeader(http.StatusOK)
					return
				}
				w.Header().Set("Retry-After", tc.retryAfter)
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			origin, err := url.Parse(server.URL + "/")
			if err != nil {
				t.Fatal(err)
			}
			archive := registryArchive{client: server.Client(), origin: *origin}
			reply, err := archive.get(t.Context(), "blobs", "digest")
			if reply != nil {
				_ = reply.Body.Close()
			}
			if !errors.Is(err, tc.want) || int(calls.Load()) != tc.calls {
				t.Fatalf("calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}

func TestRegistryStalledBlobStopsAtWorkDeadline(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4")
		_, _ = w.Write([]byte("a"))
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	origin, err := url.Parse(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	archive := registryArchive{client: server.Client(), origin: *origin, archive: tar.NewWriter(io.Discard),
		written: make(map[string]int64), remaining: 4}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	err = archive.blob(ctx, registryDescriptor{Digest: registryDigest(sha256.Sum256([]byte("abcd"))), Size: 4})
	select {
	case <-started:
	default:
		t.Fatal("blob transfer never started")
	}
	if !errors.Is(err, errcode.PROVIDER002) || !errors.Is(ctx.Err(), context.DeadlineExceeded) || len(archive.written) != 0 {
		t.Fatalf("partial transfer err=%v ctx=%v recorded=%v", err, ctx.Err(), archive.written)
	}
}

type registryRoundTrip func(*http.Request) (*http.Response, error)

func (f registryRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type registryTestBody struct {
	io.Reader
	closes int
}

func (b *registryTestBody) Close() error {
	b.closes++
	return nil
}

func testRegistryPull(transport registryRoundTrip, dst io.Writer) *registryArchive {
	return &registryArchive{
		client:  &http.Client{Transport: transport},
		origin:  url.URL{Scheme: "https", Host: "registry.example", Path: "/v2/team/image/"},
		archive: tar.NewWriter(dst), written: make(map[string]int64), remaining: 4,
	}
}

func TestRegistryRetriesOnlyTransientFailuresBeforeResponse(t *testing.T) {
	for _, tc := range []struct {
		name        string
		first, next error
		calls       int
		want        error
	}{
		{"reset", &net.OpError{Op: "read", Err: errors.New("connection reset")}, nil, 2, nil},
		{"timeout", &net.DNSError{IsTimeout: true}, nil, 2, nil},
		{"retry exhausted", io.ErrUnexpectedEOF, io.EOF, 2, errcode.PROVIDER002},
		{"canceled", context.Canceled, nil, 1, errcode.PROVIDER002},
		{"unclassified", errors.New("transport error"), nil, 1, errcode.PROVIDER002},
		{"denied", ErrDestination, nil, 1, errRegistryImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				failures := []error{tc.first, tc.next}
				archive := testRegistryPull(func(*http.Request) (*http.Response, error) {
					calls++
					if err := failures[calls-1]; err != nil {
						return nil, err
					}
					return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
				}, io.Discard)
				reply, err := archive.get(t.Context(), "manifests", "digest")
				if reply != nil {
					_ = reply.Body.Close()
				}
				if calls != tc.calls || !errors.Is(err, tc.want) || (reply == nil) != (tc.want != nil) {
					t.Fatalf("calls=%d err=%v", calls, err)
				}
			})
		})
	}
}

func TestRegistryDeadlineStopsRetryAfterClosingResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		body := &registryTestBody{Reader: http.NoBody}
		calls := 0
		archive := testRegistryPull(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: body}, nil
		}, io.Discard)
		reply, err := archive.get(ctx, "blobs", "digest")
		if reply != nil {
			_ = reply.Body.Close()
		}
		if !errors.Is(err, errcode.PROVIDER002) || !errors.Is(ctx.Err(), context.DeadlineExceeded) || calls != 1 || body.closes != 1 {
			t.Fatalf("calls=%d closes=%d err=%v ctx=%v", calls, body.closes, err, ctx.Err())
		}
	})
}

func TestRegistryCanceledResponseClosesBeforeBlobWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	body := &registryTestBody{Reader: strings.NewReader("abcd")}
	var output bytes.Buffer
	archive := testRegistryPull(func(*http.Request) (*http.Response, error) {
		cancel()
		return &http.Response{StatusCode: http.StatusOK, ContentLength: 4, Body: body}, nil
	}, &output)
	err := archive.blob(ctx, registryDescriptor{Digest: registryDigest(sha256.Sum256([]byte("abcd"))), Size: 4})
	if !errors.Is(err, errcode.PROVIDER002) || body.closes != 1 || output.Len() != 0 {
		t.Fatalf("canceled response err=%v closes=%d written=%d", err, body.closes, output.Len())
	}
}

func TestRegistryInterruptedBlobIsNeverRecordedOrReplayed(t *testing.T) {
	reader, writer := io.Pipe()
	_ = reader.Close()
	defer func() { _ = writer.Close() }()
	for _, tc := range []struct {
		name string
		src  io.Reader
		dst  io.Writer
		want error
	}{
		{"header write failure", strings.NewReader("abcd"), writer, io.ErrClosedPipe},
		{"short body", strings.NewReader("ab"), io.Discard, errcode.PROVIDER002},
		{"last bytes with error", iotest.DataErrReader(iotest.TimeoutReader(strings.NewReader("abcd"))), io.Discard, errcode.PROVIDER002},
		{"bad digest", strings.NewReader("abce"), io.Discard, errRegistryImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &registryTestBody{Reader: tc.src}
			calls := 0
			archive := testRegistryPull(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: http.StatusOK, ContentLength: 4, Body: body}, nil
			}, tc.dst)
			err := archive.blob(t.Context(), registryDescriptor{Digest: registryDigest(sha256.Sum256([]byte("abcd"))), Size: 4})
			if !errors.Is(err, tc.want) || len(archive.written) != 0 || archive.remaining != 4 || calls != 1 || body.closes != 1 {
				t.Fatalf("err=%v written=%v remaining=%d calls=%d closes=%d", err, archive.written, archive.remaining, calls, body.closes)
			}
		})
	}
}
