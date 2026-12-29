package bootstrap

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/signing"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

func previewTestScope() previewaccess.Scope {
	return previewaccess.Scope{Installation: work.ID{1}, Organization: work.ID{2}, Group: work.ID{3}, Agent: work.ID{4}, Enrollment: 1, Zone: "pr.example.test"}
}

func TestPreviewConfigRoles(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() <= 0 {
		t.Skip("requires unprivileged Linux process credentials")
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cfg := previewAccessConfig{Scope: previewTestScope(), Socket: "/run/codename-preview/signer.sock", PeerUID: 1, PublicKey: hex.EncodeToString(pub)}
	if os.Geteuid() == 1 {
		cfg.PeerUID = 2
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "access.json")
	t.Setenv(previewConfigEnv, file)
	write := func(cfg previewAccessConfig) {
		t.Helper()
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o400); err != nil {
			t.Fatal(err)
		}
	}
	write(cfg)
	const origin = "https://admin.example.test"
	if api, err := configuredPreviewAPI(cfg.Scope.Installation, origin); err != nil || api == nil || api.Scope != cfg.Scope {
		t.Fatalf("API configuration: %v", err)
	}
	checkPreviewOrigins(t, cfg.Scope.Installation)
	if _, err := readPreviewConfig(work.ID{9}, false); err == nil {
		t.Fatal("accepted another installation")
	}
	if _, err := readPreviewConfig(cfg.Scope.Installation, true); err == nil {
		t.Fatal("accepted API configuration for the signer")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	checkPreviewSignerFiles(t, dir, file, cfg, write)
}

func checkPreviewOrigins(t *testing.T, installation work.ID) {
	t.Helper()
	for _, other := range []string{"https://pr.example.test", "https://branch.pr.example.test", "http://admin.example.test", ""} {
		if _, err := configuredPreviewAPI(installation, other); err == nil {
			t.Errorf("origin %q", other)
		}
	}
}

func checkPreviewSignerFiles(t *testing.T, dir, file string, cfg previewAccessConfig, write func(previewAccessConfig)) {
	t.Helper()
	cfg.SeedFile = filepath.Join(dir, "private", "seed")
	cfg.StateFile = filepath.Join(dir, "shared", previewStateName)
	write(cfg)
	if _, err := readPreviewConfig(cfg.Scope.Installation, true); err != nil {
		t.Fatal(err)
	}
	if _, err := readPreviewConfig(cfg.Scope.Installation, false); err == nil {
		t.Fatal("accepted secret location on the API")
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPreviewConfig(cfg.Scope.Installation, true); err == nil {
		t.Fatal("accepted world-readable config")
	}
	cfg.SeedFile = filepath.Join(filepath.Dir(cfg.StateFile), "seed")
	if cfg.validate(true) == nil {
		t.Fatal("accepted private key in the edge state directory")
	}
}

func TestPreviewPrivatePublication(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Unix file modes")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, previewStateName)
	for _, value := range []string{"initial", "replacement"} {
		if err := publishPreviewState(path, value); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0o640 {
			t.Fatalf("state file: %v %v", info, err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != value {
			t.Fatal("wrong state contents")
		}
	}
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := publishPreviewState(path, "ignored"); err == nil {
		t.Fatal("accepted writable directory")
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".original", path); err != nil {
		t.Fatal(err)
	}
	if err := publishPreviewState(path, "ignored"); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestPreviewSignerRequiresPublishedState(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		t.Fatal(err)
	}
	key, err := signing.NewEd25519(seed)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	scope := previewTestScope()
	c := previewaccess.Candidate{Project: work.ID{5}, Environment: work.ID{6}, Application: work.ID{7}, Number: 2, Generation: 7, Head: strings.Repeat("a", 40), Host: "pr-2-blog-preview." + scope.Zone, Expires: now.Add(time.Hour).UnixMicro()}
	ticket := previewaccess.Ticket{Scope: scope, Candidate: c, Trust: 1, ID: work.ID{8}, Subject: work.ID{9}, Kind: previewaccess.Member, Issued: now.UnixMicro(), ExchangeBefore: now.Add(time.Minute).UnixMicro(), Expires: c.Expires}
	route := previewaccess.Route{Candidate: c, Revision: work.ID{10}, Backend: netip.MustParseAddrPort("10.1.1.8:3000"), Until: c.Expires, Active: []work.ID{ticket.ID}}
	state := previewaccess.State{Scope: scope, Trust: 1, Issued: now.UnixMicro(), Routes: []previewaccess.Route{route}}
	published := ""
	s := &previewSigner{cfg: scope, key: key, serial: make(chan struct{}, 1),
		review: func(context.Context, previewaccess.Scope, work.ID, postgres.VerifyPreviewBackend) (previewaccess.State, previewaccess.Ticket, error) {
			return state, ticket, nil
		},
		publish: func(string) error { return errors.New("disk unavailable") }}
	reject := func(org, id work.ID) {
		t.Helper()
		if value, err := s.issue(t.Context(), org, id); err == nil || value != "" {
			t.Fatal("issued with invalid approval")
		}
	}
	reject(scope.Organization, ticket.ID)
	s.publish = func(value string) error { published = value; return nil }
	reject(work.ID{75}, ticket.ID)
	reject(scope.Organization, work.ID{23})
	raw, err := s.issue(t.Context(), scope.Organization, ticket.ID)
	if err != nil {
		t.Fatal(err)
	}
	pk := key.PublicKey()
	got, err := previewaccess.VerifyTicket(raw, pk[:], time.Now())
	if err != nil || got != ticket {
		t.Fatal("invalid ticket")
	}
	active, err := previewaccess.VerifyState(published, pk[:], time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := active.Allows(got, time.Now()); !ok {
		t.Fatal("ticket not in published state")
	}
	state.Issued = now.Add(-previewaccess.StateTTL).UnixMicro()
	reject(scope.Organization, ticket.ID)
	state.Issued = now.UnixMicro()
	state.Routes = nil
	reject(scope.Organization, ticket.ID)
	state.Routes = []previewaccess.Route{route}
	ticket.Candidate.Generation++
	reject(scope.Organization, ticket.ID)
	ticket.Candidate = c
	ticket.Issued = now.Add(-2 * time.Minute).UnixMicro()
	ticket.ExchangeBefore = now.Add(-time.Minute).UnixMicro()
	reject(scope.Organization, ticket.ID)
}
