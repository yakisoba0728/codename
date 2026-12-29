package traefik

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/netip"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const previewPath = watchDir + "/codename-preview.yml"
const previewMarker = "# codename preview listener v1\n"

var previewLabel = regexp.MustCompile(`^pr-[1-9][0-9]{0,9}-[a-z0-9]([a-z0-9-]*[a-z0-9])?-preview$`)

func (r *Renderer) reserves(host runtime.ApprovedHostname) bool {
	_, reserved := r.reserved[host]
	return reserved || r.previewZone != "" && (string(host) == r.previewZone || strings.HasSuffix(string(host), "."+r.previewZone))
}

// Called before recovering ordinary routes. A crash must never leave a stale
// router pointing at a port which may now be owned by another process.
func (r *Renderer) reservePreviewZone(zone string) error {
	if zone != "" && !validate.ApplicationHostname(zone) {
		return ErrRoute
	}
	r.previewZone = zone
	for host := range r.reserved {
		if zone != "" && (string(host) == zone || strings.HasSuffix(string(host), "."+zone)) {
			return ErrRoute
		}
	}
	return r.clearPreview()
}

func (r *Renderer) clearPreview() error {
	raw, err := r.readRegular(previewPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !bytes.HasPrefix(raw, []byte(previewMarker)) {
		return ErrRoute
	}
	if err := r.root.Remove(previewPath); err != nil {
		return ErrRoute
	}
	return r.syncDir(watchDir)
}

// PublishPreviews creates exact HTTPS routers only. A pre-provisioned TLS
// certificate is required. No resolver, DNS action or app backend is emitted.
func (r *Renderer) PublishPreviews(listener netip.AddrPort, hosts []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.previewZone == "" || !listener.Addr().IsLoopback() || listener.Addr().Zone() != "" ||
		listener.Port() == 0 || len(hosts) > previewaccess.MaxRoutes {
		return ErrRoute
	}
	if len(hosts) == 0 {
		return r.clearPreview()
	}
	routers := make(map[string]any, len(hosts))
	for _, host := range hosts {
		label, ok := strings.CutSuffix(host, "."+r.previewZone)
		if !ok || !validate.ApplicationHostname(host) || !previewLabel.MatchString(label) ||
			routers[label] != nil || r.owners[runtime.ApprovedHostname(host)] != (runtime.ID{}) {
			return ErrRoute
		}
		routers[label] = map[string]any{"rule": "Host(\x60" + host + "\x60)", "service": "codename-preview",
			"entryPoints": []string{r.entryPoint}, "tls": struct{}{}}
	}
	load := map[string]any{"passHostHeader": true, "servers": []map[string]string{{"url": "http://" + listener.String()}}}
	body, err := json.Marshal(map[string]any{"http": map[string]any{"routers": routers,
		"services": map[string]any{"codename-preview": map[string]any{"loadBalancer": load}}}})
	if err != nil || len(body)+len(previewMarker) > maxFileSize {
		return ErrRoute
	}
	if err := r.writeAtomic(previewPath, append([]byte(previewMarker), body...), 0o644); err != nil {
		return err
	}
	return r.syncDir(watchDir)
}
