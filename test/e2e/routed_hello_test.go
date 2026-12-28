//go:build linux && deploy && integration

package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
)

// TestRoutedHelloCLI uses a docker image save layout from docs/examples/hello.
// Its manifests, configurations and layers are published without re-encoding.
func TestRoutedHelloCLI(t *testing.T) {
	layout := os.Getenv("CN_E2E_HELLO_LAYOUT")
	if layout == "" {
		t.Skip("set CN_E2E_HELLO_LAYOUT to the verified layout of the two Hello images")
	}
	v1, v2 := helloImages(t, layout)
	s := startStackProfile(t, "standard", prepareRoleEdge)
	r, edge := s.installRoutedCLI(t, v1, v2)
	scope := r.declareRoutedCLI(t, v1, "/ready")

	first := r.deployRoutedCLI(t, scope, v1.digest)
	before := r.checkHelloRelease(t, edge, scope, first, v1)
	second := r.deployRoutedCLI(t, scope, v2.digest)
	after := r.checkHelloRelease(t, edge, scope, second, v2)
	if *after.ActiveRevision == *before.ActiveRevision || after.RollbackRevision == nil ||
		*after.RollbackRevision != *before.ActiveRevision {
		t.Fatal("the operator cannot select the first revision as the previous healthy version")
	}

	rollback := s.applyRoutedCLI(t, scope, "release", "rollback", "hello", "--previous")
	restored := r.checkHelloRelease(t, edge, scope, rollback, v1)
	if *restored.ActiveRevision != *before.ActiveRevision {
		t.Fatal("rollback did not restore the exact first revision")
	}
	assertRoleCanaries(t, s)
	t.Log("CLI deployment, replacement and rollback returned v1, v2 and v1 over HTTPS")
}

func helloImages(t *testing.T, layout string) (routedCLIImage, routedCLIImage) {
	t.Helper()
	if !filepath.IsAbs(layout) || runtime.GOARCH != "amd64" {
		t.Fatal("the packaged Hello example requires an absolute layout path on linux/amd64")
	}
	data, err := os.ReadFile(filepath.Join(layout, "index.json"))
	require(t, err)
	var index struct {
		Manifests []struct {
			ociDescriptor
			Annotations map[string]string `json:"annotations"`
		} `json:"manifests"`
	}
	require(t, json.Unmarshal(data, &index))
	images := map[string]routedCLIImage{}
	for _, entry := range index.Manifests {
		tag := entry.Annotations["org.opencontainers.image.ref.name"]
		if (tag != "v1" && tag != "v2") || images[tag].digest != "" {
			t.Fatal("the Hello layout must contain only one v1 and one v2")
		}
		// Only read content-addressed objects. The publisher verifies each
		// referenced blob again before it uploads to the isolated registry.
		hex, ok := strings.CutPrefix(entry.Digest, "sha256:")
		if !ok || len(hex) != 64 || strings.Trim(hex, "0123456789abcdef") != "" {
			t.Fatal("expected a SHA-256 manifest digest")
		}
		manifest, err := os.ReadFile(filepath.Join(layout, "blobs", "sha256", hex))
		require(t, err)
		if digestOf(manifest) != entry.Digest || entry.Size != int64(len(manifest)) {
			t.Fatal("the indexed Hello manifest differs from its descriptor")
		}
		images[tag] = routedCLIImage{tag: tag, layout: layout, digest: entry.Digest}
	}
	if len(images) != 2 || images["v1"].digest == images["v2"].digest {
		t.Fatal("expected two distinct Hello releases")
	}
	return images["v1"], images["v2"]
}

func (r *deployTenant) checkHelloRelease(t *testing.T, edge *roleEdge, scope []string, op server.Operation, image routedCLIImage) server.ReleasePlacementState {
	t.Helper()
	route := r.checkRouteGeneration(t, op.Metadata.Uid)
	backends, err := edge.servingBackends(t.Context(), route)
	require(t, err)
	if len(backends) != 1 {
		t.Fatal("expected only the installed workload server on the route")
	}
	r.stack.nodeBackend(t, r.node, backends)
	live := r.servingWorkload(t, r.node, image.digest)
	var releases server.ReleasePage
	r.stack.reviewCLI(append([]string{"release", "list", "hello", "--org", r.stack.org}, scope...), "", &releases)
	if len(releases.Items) == 0 || releases.Items[0].Status == nil || releases.Items[0].Status.Placements == nil ||
		len(*releases.Items[0].Status.Placements) != 1 {
		t.Fatal("expected one placement in the most recent CLI release")
	}
	state := (*releases.Items[0].Status.Placements)[0]
	if state.ActiveRevision == nil || state.ActiveRevision.String() != live.Revision {
		t.Fatal("the active revision reported by the CLI differs from the running container")
	}
	for path, want := range map[string]string{"/ready": "ok\n", "/version.txt": image.tag + "\n"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+edge.public+path, nil)
		require(t, err)
		req.Host = roleRouteHost
		resp, err := edge.client.Do(req)
		require(t, err)
		body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
		require(t, resp.Body.Close())
		require(t, err)
		if resp.StatusCode != http.StatusOK || string(body) != want {
			t.Fatalf("the HTTPS response for %s does not match Hello %s", path, image.tag)
		}
	}
	t.Logf("Hello %s matched CLI release, container digest, route and HTTPS readiness and version", image.tag)
	return state
}
