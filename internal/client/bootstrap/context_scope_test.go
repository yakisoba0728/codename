package bootstrap

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
)

const (
	fixtureOrg         = "00000000-0000-4000-8000-000000000017"
	fixtureProject     = "00000000-0000-4000-8000-000000000021"
	fixtureEnvironment = "00000000-0000-4000-8000-000000000032"
)

func TestSavedScopePreservesLoginAndTrust(t *testing.T) {
	for _, initialOrg := range []string{"", fixtureOrg} {
		t.Run("org-"+initialOrg, func(t *testing.T) {
			testScopePersistence(t, initialOrg)
		})
	}
}

func testScopePersistence(t *testing.T, initialOrg string) {
	ctx := t.Context()
	before := contextEntry{Server: "https://localhost:7400", CAFile: "local-ca.pem", Organization: initialOrg,
		SSH: &cli.SSHConnection{Endpoint: "operator@node.test"}, CredentialRef: "session", Output: "json"}
	other := contextEntry{Server: "https://other.example", CredentialRef: "other"}
	store := &contextStore{dir: t.TempDir()}
	data, err := json.Marshal(contextFile{Active: "other", Contexts: map[string]contextEntry{"team": before, "other": other}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.dir, contextsName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Load(ctx, "team")
	if err != nil {
		t.Fatal(err)
	}
	next := saved
	next.Organization, next.Project, next.Environment = fixtureOrg, fixtureProject, fixtureEnvironment
	if err := store.saveScope(ctx, saved, next); err != nil {
		t.Fatal(err)
	}
	if err := store.saveScope(ctx, saved, next); !errors.Is(err, errContext) {
		t.Fatal("accepted stale profile after another write")
	}
	reloaded, err := store.Load(ctx, "team")
	if err != nil || reloaded != next || store.selected.account() != before.account() || store.selected.CAFile != before.CAFile {
		t.Fatal("scope update changed the stored login or TLS settings")
	}
	file, err := store.read(ctx)
	if err != nil || file.Active != "other" || file.Contexts["other"] != other {
		t.Fatal("scope update changed a different profile")
	}

	checkScopeRenewal(t, store, before, next)
}

func checkScopeRenewal(t *testing.T, store *contextStore, before contextEntry, next cli.SavedContext) {
	t.Helper()
	ctx := t.Context()
	root, err := store.open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	renewed, err := store.sessionEntry(ctx, root, cli.Connection{Origin: before.Server, Organization: fixtureOrg})
	if err != nil || renewed.account() != before.account() || renewed.saved("team") != next {
		t.Fatal("session renewal lost the selected scope or moved the keyring account")
	}
	conflict := next
	conflict.Organization = fixtureEnvironment
	if err := store.saveScope(ctx, next, conflict); !errors.Is(err, errContext) {
		t.Fatal("scope selection crossed the organization boundary")
	}
}
