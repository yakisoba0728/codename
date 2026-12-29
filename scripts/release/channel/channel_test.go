//go:build linux

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/update"
)

// Keep TUF verification and the installed client's exec path real. Only
// Sigstore is substituted; the lab envelope contains the SHA-256 it covers.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "fixture-cosign" {
		want := []string{"verify-blob", "--certificate-identity", identity, "--certificate-oidc-issuer", issuer, "--trusted-root"}
		a := os.Args[1:]
		if len(a) != 11 || !slices.Equal(a[:6], want) || a[7] != "--offline" || a[8] != "--bundle" || fixtureVerify(context.Background(), a[10], a[9]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fixtureVerify(_ context.Context, file, bundle string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(bundle)
	if err != nil {
		return err
	}
	if string(sig) != digest(data) {
		return errors.New("signature does not cover this file")
	}
	return nil
}

type fixture struct {
	keys     map[string]ed25519.PrivateKey
	minorPin string
	o        options
	p        plan
	now      time.Time
	dir      string
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	must(t, err)
	return data
}

func jsonFile(t *testing.T, name string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	must(t, os.WriteFile(name, b, 0600))
}

func setup(t *testing.T) *fixture {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	f := &fixture{dir: dir, keys: make(map[string]ed25519.PrivateKey), now: now}
	for _, role := range []string{"root", "root-spare", "targets", "targets-spare", "snapshot", "timestamp"} {
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		must(t, err)
		f.keys[role] = key
		der, err := x509.MarshalPKIXPublicKey(pub)
		must(t, err)
		must(t, writeNew(filepath.Join(dir, role+".pem"), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	}
	anchor := filepath.Join(dir, "root.json")
	planPath := filepath.Join(dir, "init.json")
	jsonFile(t, planPath, bootstrap{Expires: now.Add(365 * 24 * time.Hour)})
	work := filepath.Join(dir, "root-sign")
	args := []string{"root", "-keys", dir, "-work", work, "-out", anchor, "-plan", planPath, "-spare"}
	if err := run(t.Context(), args); !errors.Is(err, errPending) {
		t.Fatalf("root request: %v", err)
	}
	sign(t, work, "root", f.keys["root-spare"])
	must(t, run(t.Context(), args))
	f.o = options{root: anchor, work: filepath.Join(dir, "round1"), out: filepath.Join(dir, "repo1"), bundle: filepath.Join(dir, "rc")}
	f.p = plan{RootSHA256: digest(read(t, anchor)), Generation: 1, TimestampExpires: now.Add(12 * time.Hour), SnapshotExpires: now.Add(7 * 24 * time.Hour), TargetsExpire: now.Add(60 * 24 * time.Hour),
		Promotion: &promotion{Source: strings.Repeat("1", 40), Channel: "beta", Version: "v0.1.0-rc.1", MinSafeVersion: "v0.1.0-rc.1",
			PublishedAt: now.Add(-time.Hour), ObservedSince: now.Add(-49 * time.Hour), CompatibleUntil: now.Add(24 * time.Hour)}}
	must(t, privateWork(f.o.work))
	f.makeBundle(t)
	return f
}

func (f *fixture) makeBundle(t *testing.T) {
	t.Helper()
	p := f.p.Promotion
	var sums strings.Builder
	add := func(name, text string) {
		must(t, writeNew(filepath.Join(f.o.bundle, name), []byte(text)))
		fmt.Fprintf(&sums, "%s  %s\n", digest([]byte(text)), name)
	}
	add("CHANNEL", "rc\n")
	add("VERSION", p.Version+"\n")
	add("SOURCE_COMMIT", p.Source+"\n")
	for _, n := range []string{update.Server, update.Agent} {
		content := n + " " + p.Version
		add("linux-amd64/"+n, content)
		add("linux-amd64/"+n+".sigstore.json", digest([]byte(content)))
	}
	raw := []byte(sums.String())
	p.ManifestSHA256 = digest(raw)
	must(t, writeNew(filepath.Join(f.o.bundle, "SHA256SUMS"), raw))
	must(t, writeNew(filepath.Join(f.o.bundle, "SHA256SUMS.sigstore.json"), []byte(p.ManifestSHA256)))
}

func sign(t *testing.T, work, role string, key ed25519.PrivateKey) {
	t.Helper()
	data := read(t, filepath.Join(work, role+".payload"))
	must(t, writeNew(filepath.Join(work, role+".sig"), ed25519.Sign(key, data)))
}

func (f *fixture) finish(t *testing.T, roles ...string) {
	t.Helper()
	f.signAndStage(t, fixtureVerify, roles...)
}

func (f *fixture) signAndStage(t *testing.T, verifier update.SignatureVerifier, roles ...string) {
	t.Helper()
	for _, role := range roles {
		err := f.o.stage(t.Context(), f.p, f.now, verifier)
		if !errors.Is(err, errPending) || newPath(f.o.out) != nil {
			t.Fatalf("expected %s request only, got %v", role, err)
		}
		key := role
		if f.o.spare && role == "targets" {
			key += "-spare"
		}
		sign(t, f.o.work, role, f.keys[key])
	}
	must(t, f.o.stage(t.Context(), f.p, f.now, verifier))
}

func (f *fixture) advance(t *testing.T) {
	t.Helper()
	f.p.Generation++
	f.p.PreviousTimestampSHA256 = digest(read(t, filepath.Join(f.o.out, "metadata/timestamp.json")))
	f.o.previous = f.o.out
	f.o.out = filepath.Join(f.dir, fmt.Sprintf("repo%d", f.p.Generation))
	f.o.work = filepath.Join(f.dir, fmt.Sprintf("round%d", f.p.Generation))
	must(t, privateWork(f.o.work))
}

func (f *fixture) client(t *testing.T, component, channel string) update.Repository {
	t.Helper()
	cosign := filepath.Join(f.dir, "fixture-cosign")
	if _, err := os.Stat(cosign); errors.Is(err, os.ErrNotExist) {
		exe, err := os.Executable()
		must(t, err)
		must(t, os.WriteFile(cosign, read(t, exe), 0755))
		must(t, os.Chmod(cosign, 0755))
	}
	return f.verifiedClient(t, component, channel, update.KeylessPolicy{Executable: cosign, Identity: identity, Issuer: issuer, TrustedRoot: f.o.root})
}

func (f *fixture) verifiedClient(t *testing.T, component, channel string, policy update.KeylessPolicy) update.Repository {
	t.Helper()
	state := filepath.Join(f.dir, "cache-"+component+"-"+channel+"-"+f.minorPin)
	unlock, err := update.Lock(state)
	must(t, err)
	t.Cleanup(unlock)
	cfg := update.Config{Repository: "https://updates.example.invalid", RootFile: f.o.root, RootSHA256: f.p.RootSHA256,
		Component: component, Channel: channel, StateDir: state, MinorPin: f.minorPin,
		Keyless: policy}
	repo, err := update.NewRepository(cfg, func(_ context.Context, raw string, limit int64) (int, []byte, error) {
		u, err := url.Parse(raw)
		if err != nil {
			return 0, nil, err
		}
		data, err := os.ReadFile(filepath.Join(f.o.out, u.Path))
		if errors.Is(err, os.ErrNotExist) {
			return 404, nil, nil
		}
		return 200, data, err
	}, io.Discard)
	must(t, err)
	return repo
}

func download(t *testing.T, repo update.Repository, version, want string) {
	t.Helper()
	view, err := repo.Open(t.Context())
	must(t, err)
	b, err := view.Download(t.Context(), version, nil)
	must(t, err)
	if string(b) != want {
		t.Fatalf("unexpected downloaded bytes: %q", b)
	}
}

func TestDetachedPublicationThroughInstalledClient(t *testing.T) {
	f := setup(t)
	f.o.spare = true
	f.finish(t, "targets", "snapshot", "timestamp")
	v := f.p.Promotion.Version
	server := f.client(t, update.Server, "beta")
	agent := f.client(t, update.Agent, "beta")
	download(t, server, v, update.Server+" "+v)
	download(t, agent, v, update.Agent+" "+v)
	f.advance(t)
	f.p.Promotion.Channel = "stable"
	f.finish(t, "targets", "snapshot", "timestamp")
	download(t, f.client(t, update.Server, "stable"), v, update.Server+" "+v)
	f.advance(t)
	f.p.Promotion = nil
	f.o.bundle = ""
	f.p.TimestampExpires = f.p.TimestampExpires.Add(time.Hour)
	f.finish(t, "snapshot", "timestamp")
	download(t, server, v, update.Server+" "+v)
	f.advance(t)
	f.p.Recall = &recall{Channel: "beta", Version: v, Reason: "distribution withdrawn"}
	f.finish(t, "targets", "snapshot", "timestamp")
	view, err := agent.Open(t.Context())
	must(t, err)
	if !errors.Is(view.Latest().Recall(), update.ErrRecalled) {
		t.Fatal("client did not receive the signed recall")
	}
	if _, err := view.Download(t.Context(), v, nil); !errors.Is(err, update.ErrRecalled) {
		t.Fatalf("recalled candidate download: %v", err)
	}
}
