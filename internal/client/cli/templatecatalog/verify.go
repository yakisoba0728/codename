package templatecatalog

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"io/fs"
	"slices"
	"strings"
	"time"
)

const (
	indexType       = "application/vnd.codename.template-index.v1+json"
	manifestType    = "application/vnd.oci.image.manifest.v1+json"
	layerType       = "application/vnd.codename.template.v1+json"
	configType      = "application/vnd.oci.empty.v1+json"
	indexContext    = "codename/development-template/index/v1\x00"
	manifestContext = "codename/development-template/manifest/v1\x00"
)

type trust struct {
	version           uint64
	digest, publicKey string
}

// This binary has exactly one accepted snapshot. Pinning the version AND
// exact bytes prevents rollback and equivocation even with the public test
// vector used to create these examples. No keys are loaded from the bundle.
var development = trust{
	version:   1,
	digest:    "sha256:d998adb61283670bf601b269191e983b228e13c8f2a5a7e6be53308fcb4a502f",
	publicKey: "aa645b2c82cbadbe51d0592dfd9d06d4ab317e17939d87a99d8ddfb2123ae373",
}

type index struct {
	MediaType string    `json:"mediaType"`
	Source    string    `json:"source"`
	Version   uint64    `json:"version"`
	IssuedAt  time.Time `json:"issuedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Revoked   []string  `json:"revoked"`
	Entries   []entry   `json:"entries"`
}

type entry struct {
	Name      string     `json:"name"`
	Version   string     `json:"version"`
	Manifest  descriptor `json:"manifest"`
	Signature []byte     `json:"signature"`
}

type manifest struct {
	SchemaVersion int          `json:"schemaVersion"`
	MediaType     string       `json:"mediaType"`
	ArtifactType  string       `json:"artifactType"`
	Config        descriptor   `json:"config"`
	Layers        []descriptor `json:"layers"`
}

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int    `json:"size"`
	Data      string `json:"data,omitempty"`
}

func describe(media string, data []byte) descriptor {
	return descriptor{MediaType: media, Digest: digest(data), Size: len(data)}
}

func emptyConfig() descriptor {
	d := describe(configType, []byte("{}"))
	d.Data = "e30="
	return d
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validDigest(value string) bool {
	body, ok := strings.CutPrefix(value, "sha256:")
	raw, err := hex.DecodeString(body)
	return ok && err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == body
}

func read(files fs.FS, now time.Time, pin trust) (Catalog, error) {
	key, err := hex.DecodeString(pin.publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return Catalog{}, ErrCatalog
	}
	data, err := fs.ReadFile(files, "catalog/index.json")
	if err != nil || digest(data) != pin.digest || len(data) > 64<<10 {
		return Catalog{}, ErrCatalog
	}
	raw, err := fs.ReadFile(files, "catalog/index.sig")
	if err != nil {
		return Catalog{}, ErrCatalog
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSuffix(string(raw), "\n"))
	if err != nil || !ed25519.Verify(key, append([]byte(indexContext), data...), sig) {
		return Catalog{}, ErrCatalog
	}
	var idx index
	if json.Unmarshal(data, &idx, json.RejectUnknownMembers(true)) != nil || !idx.valid(now, pin.version, digest(key)) {
		return Catalog{}, ErrCatalog
	}
	c := Catalog{Source: Source, IndexVersion: idx.Version, IndexDigest: pin.digest, IssuedAt: idx.IssuedAt, ExpiresAt: idx.ExpiresAt}
	for _, e := range idx.Entries {
		t, err := e.load(files, key, idx.Revoked)
		if err != nil {
			return Catalog{}, err
		}
		c.Templates = append(c.Templates, t)
	}
	return c, nil
}

func (idx index) valid(now time.Time, version uint64, signer string) bool {
	if idx.MediaType != indexType || idx.Source != Source || idx.Version != version || idx.IssuedAt.IsZero() ||
		now.Before(idx.IssuedAt) || !now.Before(idx.ExpiresAt) || idx.Revoked == nil || len(idx.Entries) != 3 {
		return false
	}
	for _, revoked := range idx.Revoked {
		if !validDigest(revoked) || revoked == signer {
			return false
		}
	}
	for i, name := range []string{PostgreSQL, Umami, UptimeKuma} {
		if idx.Entries[i].Name != name || idx.Entries[i].Version != templateVersion {
			return false
		}
	}
	return true
}

func (e entry) load(files fs.FS, key ed25519.PublicKey, revoked []string) (Template, error) {
	// Names are a closed set checked in index.valid before any path lookup.
	raw, err := fs.ReadFile(files, "catalog/"+e.Name+".manifest.json")
	if err != nil || len(raw) > 64<<10 || e.Manifest != describe(manifestType, raw) ||
		!ed25519.Verify(key, append([]byte(manifestContext), raw...), e.Signature) {
		return Template{}, ErrCatalog
	}
	var m manifest
	if json.Unmarshal(raw, &m, json.RejectUnknownMembers(true)) != nil || m.SchemaVersion != 2 ||
		m.MediaType != manifestType || m.ArtifactType != layerType || m.Config != emptyConfig() || len(m.Layers) != 1 {
		return Template{}, ErrCatalog
	}
	body, err := fs.ReadFile(files, "catalog/"+e.Name+".json")
	if err != nil || len(body) > 64<<10 || m.Layers[0] != describe(layerType, body) {
		return Template{}, ErrCatalog
	}
	t, err := e.decode(body)
	if err != nil {
		return Template{}, err
	}
	_, image, _ := strings.Cut(t.Image, "@")
	t.Revoked = slices.Contains(revoked, t.Digest) || slices.Contains(revoked, m.Layers[0].Digest) ||
		slices.Contains(revoked, image) || slices.Contains(revoked, t.PlatformDigest)
	return t, nil
}
