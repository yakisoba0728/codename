package templatecatalog

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
	"testing/fstest"
	"time"
)

// This vector is public and deterministic. It cannot authorize new templates:
// the CLI independently pins the exact index bytes. Never use it to publish.
func fixtureVector() ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("codename/development-template/fixture-only/v1"))
	return ed25519.NewKeyFromSeed(seed[:])
}

func fixtureJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(raw, '\n')
}

type fixture struct {
	files fstest.MapFS
	idx   index
}

func examples(t *testing.T) fixture {
	t.Helper()
	f := fixture{files: fstest.MapFS{}, idx: index{
		MediaType: indexType, Source: Source, Version: 1, Revoked: []string{},
		IssuedAt:  time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2027, 12, 28, 0, 0, 0, 0, time.UTC),
	}}
	for _, name := range []string{PostgreSQL, Umami, UptimeKuma} {
		path := "catalog/" + name + ".json"
		body, err := bundled.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.files[path] = &fstest.MapFile{Data: body}
		m := manifest{SchemaVersion: 2, MediaType: manifestType, ArtifactType: layerType, Config: emptyConfig(),
			Layers: []descriptor{describe(layerType, body)}}
		f.addManifest(name, fixtureJSON(t, m))
	}
	return f
}

func (f *fixture) addManifest(name string, raw []byte) {
	f.files["catalog/"+name+".manifest.json"] = &fstest.MapFile{Data: raw}
	e := entry{Name: name, Version: templateVersion, Manifest: describe(manifestType, raw),
		Signature: ed25519.Sign(fixtureVector(), append([]byte(manifestContext), raw...))}
	for i, item := range f.idx.Entries {
		if item.Name == name {
			f.idx.Entries[i] = e
			return
		}
	}
	f.idx.Entries = append(f.idx.Entries, e)
}

func (f fixture) sign(t *testing.T) trust {
	t.Helper()
	body := fixtureJSON(t, f.idx)
	key := fixtureVector()
	sig := ed25519.Sign(key, append([]byte(indexContext), body...))
	f.files["catalog/index.json"] = &fstest.MapFile{Data: body}
	f.files["catalog/index.sig"] = &fstest.MapFile{Data: []byte(base64.StdEncoding.EncodeToString(sig) + "\n")}
	return trust{version: 1, digest: digest(body), publicKey: hex.EncodeToString(key.Public().(ed25519.PublicKey))}
}

func TestBundledDevelopmentSnapshotIsReproducible(t *testing.T) {
	f := examples(t)
	if f.sign(t) != development {
		t.Fatal("fixture no longer matches the compiled pin")
	}
	for path, file := range f.files {
		body, err := bundled.ReadFile(path)
		if err != nil || !bytes.Equal(body, file.Data) {
			t.Fatalf("unexpected bytes in %s", path)
		}
	}
}
