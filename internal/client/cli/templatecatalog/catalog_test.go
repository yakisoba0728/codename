package templatecatalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
)

var fixtureTime = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

func TestDevelopmentCatalogRequiresExactPinsAndTarget(t *testing.T) {
	c, err := Read(fixtureTime)
	if err != nil || c.Official || c.Source != Source || c.IndexDigest != development.digest || len(c.Templates) != 3 {
		t.Fatal(c, err)
	}
	for _, item := range c.Templates {
		t.Run(item.Name, func(t *testing.T) {
			chosen, err := c.Select(item.Name, item.Version, item.Digest)
			if err != nil || !chosen.AcceptsImage(chosen.Image) || item.Revoked {
				t.Fatal("failed to select exact pin")
			}
			for _, pin := range [][3]string{
				{item.Name, "", item.Digest}, {item.Name, "latest", item.Digest},
				{item.Name, item.Version, ""}, {item.Name, item.Version, item.PlatformDigest},
				{"../" + item.Name, item.Version, item.Digest},
			} {
				if _, err := c.Select(pin[0], pin[1], pin[2]); !errors.Is(err, ErrPin) {
					t.Fatal("accepted an unknown template or an incomplete pin")
				}
			}
			checkMirror(t, item)
			checkTarget(t, item)
		})
	}
}

func checkTarget(t *testing.T, item Template) {
	t.Helper()
	target := work.TemplateTarget{Engine: work.TemplateEngine{OS: "linux", Architecture: "amd64", CPUs: 1, MemoryBytes: 1 << 30},
		Product: item.MinVersion, Capabilities: slices.Clone(item.Requires.Capabilities)}
	if !item.Matches(target) {
		t.Fatal("rejected required capabilities")
	}
	for _, change := range []func(*work.TemplateTarget){
		func(x *work.TemplateTarget) { x.Engine.OS = "windows" },
		func(x *work.TemplateTarget) { x.Engine.Architecture = "arm64" },
		func(x *work.TemplateTarget) { x.Engine.CPUs = 0 },
		func(x *work.TemplateTarget) { x.Engine.MemoryBytes-- },
		func(x *work.TemplateTarget) { x.Product = "0.1.0" },
		func(x *work.TemplateTarget) { x.Product = "0.3.0" },
		func(x *work.TemplateTarget) { x.Capabilities = x.Capabilities[:len(x.Capabilities)-1] },
	} {
		changed := target
		change(&changed)
		if item.Matches(changed) {
			t.Fatal("accepted an unverified target")
		}
	}
}

func checkMirror(t *testing.T, item Template) {
	t.Helper()
	name, pin, _ := strings.Cut(item.Image, "@")
	const repo = "registry.example.org:5000/library/service"
	if !item.AcceptsImage(repo + "@" + pin) {
		t.Fatal("rejected canonical mirror")
	}
	for _, image := range []string{name, repo + ":latest@" + pin, repo + "@" + item.PlatformDigest, repo + "@" + item.Digest,
		"https://" + repo + "@" + pin, "user:pass@" + repo + "@" + pin, "localhost/component@" + pin} {
		if item.AcceptsImage(image) {
			t.Fatal("accepted changed digest, tag or noncanonical repository")
		}
	}
}

func TestCatalogRejectsCorruptionAtEveryLayer(t *testing.T) {
	for file := range examplesWithIndex(t).files {
		t.Run(file, func(t *testing.T) {
			f := examplesWithIndex(t)
			f.files[file].Data[0] ^= 1
			if _, err := read(f.files, fixtureTime, development); !errors.Is(err, ErrCatalog) {
				t.Fatal("accepted corrupt bundle")
			}
		})
	}
	f := examplesWithIndex(t)
	for _, now := range []time.Time{f.idx.IssuedAt.Add(-time.Nanosecond), f.idx.ExpiresAt} {
		if _, err := read(f.files, now, development); !errors.Is(err, ErrCatalog) {
			t.Fatal("ignored signed validity period")
		}
	}
}

func examplesWithIndex(t *testing.T) fixture {
	t.Helper()
	f := examples(t)
	f.sign(t)
	return f
}

func TestReSignedIndexStillNeedsPinnedContentAndPolicy(t *testing.T) {
	f := examples(t)
	f.idx.ExpiresAt = f.idx.ExpiresAt.Add(time.Hour)
	f.sign(t)
	if _, err := read(f.files, fixtureTime, development); !errors.Is(err, ErrCatalog) {
		t.Fatal("test signature changed pinned snapshot")
	}
	for name, change := range map[string]func(*index){
		"rollback":               func(i *index) { i.Version-- },
		"future":                 func(i *index) { i.Version++ },
		"wrong media":            func(i *index) { i.MediaType = manifestType },
		"official":               func(i *index) { i.Source = "official" },
		"duplicate":              func(i *index) { i.Entries[0] = i.Entries[1] },
		"traversal":              func(i *index) { i.Entries[0].Name = "../postgresql" },
		"wrong template version": func(i *index) { i.Entries[1].Version = "1.0.1" },
		"missing revocations":    func(i *index) { i.Revoked = nil },
		"signer revoked":         func(i *index) { i.Revoked = []string{digest(fixtureVector()[32:])} },
		"invalid revocation":     func(i *index) { i.Revoked = []string{"sha256:foo"} },
		"bad signature":          func(i *index) { i.Entries[2].Signature[0] ^= 1 },
		"wrong size":             func(i *index) { i.Entries[1].Manifest.Size++ },
	} {
		t.Run(name, func(t *testing.T) {
			f := examples(t)
			change(&f.idx)
			pin := f.sign(t)
			if _, err := read(f.files, fixtureTime, pin); !errors.Is(err, ErrCatalog) {
				t.Fatal("accepted invalid simulated release")
			}
		})
	}
}

func TestRevocationPreventsNewSelectionWithoutHidingStatus(t *testing.T) {
	f := examples(t)
	c, err := Read(fixtureTime)
	if err != nil {
		t.Fatal(err)
	}
	item := c.Templates[0]
	_, image, _ := strings.Cut(item.Image, "@")
	for _, revoked := range []string{item.Digest, item.PlatformDigest, image, digest(f.files["catalog/postgresql.json"].Data)} {
		f.idx.Revoked = []string{revoked}
		pin := f.sign(t)
		c, err := read(f.files, fixtureTime, pin)
		if err != nil || !c.Templates[0].Revoked || c.Templates[1].Revoked {
			t.Fatal("incorrect revocation scope")
		}
		if _, err := c.Select(item.Name, item.Version, item.Digest); !errors.Is(err, ErrPin) {
			t.Fatal("revoked item selectable")
		}
	}
}

func TestSignedStaticSchemaRejectsExtraAuthority(t *testing.T) {
	for before, after := range map[string]string{
		`"kind": "Template"`:     `"kind":"Template","hook":"run"`,
		`"DataService"`:          `"Route"`,
		`"required": true`:       `"required":true,"default":"plaintext"`,
		`"secretRef"`:            `"string"`,
		`"amd64"`:                `"arm64"`,
		`"docker"`:               `"docker","runtime":"docker"`,
		`"cpus": 1`:              `"cpus": "1"`,
		`"/var/lib/postgresql"`:  `"/var/run/docker.sock"`,
		`"0.2.0"`:                `"0.1.0"`,
		`"docker-postgresql-18"`: `"unverified"`,
		`"sha256:32f`:            `"sha256:xxx`,
	} {
		t.Run(before, func(t *testing.T) {
			f := examples(t)
			body := f.files["catalog/postgresql.json"]
			data := bytes.Replace(body.Data, []byte(before), []byte(after), 1)
			if bytes.Equal(data, body.Data) {
				t.Fatal("ineffective test mutation")
			}
			body.Data = data
			var m manifest
			if err := json.Unmarshal(f.files["catalog/postgresql.manifest.json"].Data, &m); err != nil {
				t.Fatal(err)
			}
			m.Layers[0] = describe(layerType, data)
			f.addManifest(PostgreSQL, fixtureJSON(t, m))
			pin := f.sign(t)
			if _, err := read(f.files, fixtureTime, pin); !errors.Is(err, ErrCatalog) {
				t.Fatal("accepted invalid signed template")
			}
		})
	}
}
