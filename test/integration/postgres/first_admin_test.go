//go:build integration

package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/testkit"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

// Both the installer and the API run inside the isolated PostgreSQL fixture,
// so this exercises the shipped binary with real, distinct root and API UIDs.
func TestFirstAdminCommand(t *testing.T) {
	ctx, dsn, node := testkit.PostgresContainer(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", migrationEnv(t, dsns["migrator"], "codename_migrator"),
		"-dir", filepath.Join(root, "db/migrations"), "-table", "codename_migrations.goose_db_version", "up")

	cli := setupCommandFixture{ctx: ctx, node: node, dir: "/tmp/cn-owner-" + strings.ToLower(rand.Text())}
	cli.run(t, true, "mkdir", "-m", "0755", cli.dir)
	cli.enableCoverage(t)
	binary := buildServer(t, ctx, root, t.TempDir())
	require(t, node.CopyFileToContainer(ctx, binary, cli.path("server"), 0o755))
	installation := newFixtureID(t)
	_, err = admin.Exec(ctx, `INSERT INTO codename.installations(id,access_profile,isolation_profile,management_origin)
		VALUES($1,'local','standard','http://127.0.0.1:8181')`, installation)
	require(t, err)
	key := make([]byte, 32)
	rand.Read(key)
	defer clear(key)
	require(t, node.CopyToContainer(ctx, key, cli.path("identity"), 0o600))
	for _, role := range []string{"api", "recovery"} {
		address, err := url.Parse(dsns[role])
		require(t, err)
		address.Host = "127.0.0.1:5432"
		require(t, node.CopyToContainer(ctx, []byte(address.String()), cli.path(role+".dsn"), 0o600))
	}
	renew := []string{cli.path("server"), "init", "--resume", "--installation", installation.String(),
		"--recovery-dsn-file", cli.path("recovery.dsn"), "--identity-key-file", cli.path("identity"),
		"--setup-token-file", cli.path("setup-token")}
	token := cli.issue(t, renew)
	common := startAdminAPI(t, cli, installation.String(), key)
	password := rand.Text()
	require(t, node.CopyToContainer(ctx, []byte(password+"\n"), cli.path("password"), 0o600))
	command := func(step string, args ...string) {
		t.Helper()
		out := cli.run(t, true, append(slices.Clone(common), args...)...)
		if !strings.Contains(out, `"next":"`+step+`"`) || strings.Contains(out, token) || strings.Contains(out, password) ||
			strings.Contains(out, "cdn_recovery_") || strings.Contains(out, "otpauth:") {
			t.Fatalf("unexpected first administrator output at step %s", step)
		}
	}
	command("begin", "--status")
	begin := []string{"--account", apiAccount, "--password-file", cli.path("password")}
	command("verify", begin...)
	cli.run(t, true, "test", "!", "-e", cli.path("setup-token"))
	cli.run(t, true, "rm", cli.path("password"))
	command("verify", "--status")
	command("verify", begin...)
	secret := readAdminSecret(t, cli)
	defer clear(secret)
	code := totpCode(secret, time.Now().Unix()/30)
	require(t, node.CopyToContainer(ctx, []byte(code+"\n"), cli.path("code"), 0o600))
	complete := []string{"--resume", "--totp-file", cli.path("code")}
	command("done", complete...)
	cli.run(t, true, "test", "!", "-e", cli.path("setup-token.pending"))
	cli.run(t, true, "rm", cli.path("code"))
	codes := cli.privateAdminFile(t, "setup-token.recovery-codes")
	if len(strings.Fields(codes)) != 10 || strings.Count(codes, "cdn_recovery_") != 10 {
		t.Fatal("expected ten recovery codes")
	}
	command("done", complete...)
	command("done", begin...)
	command("done", "--status")
	cli.run(t, false, renew...)
	if cli.privateAdminFile(t, "setup-token.recovery-codes") != codes {
		t.Fatal("repeated registration changed the recovery codes")
	}
	var users, stored, writeCount int
	require(t, admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM codename.users),
		(SELECT count(*) FROM codename.recovery_codes),
		(SELECT count(*) FROM codename.installation_audit WHERE action IN ('bootstrapBegin','bootstrapComplete'))`).
		Scan(&users, &stored, &writeCount))
	if users != 1 || stored != 10 || writeCount != 2 {
		t.Fatalf("registration produced %d users, %d codes and %d writes", users, stored, writeCount)
	}
}

func startAdminAPI(t *testing.T, cli setupCommandFixture, installation string, key []byte) []string {
	t.Helper()
	uid := cli.run(t, true, "id", "-u", "nobody")
	cli.run(t, true, "install", "-d", "-m", "0700", "-o", uid, cli.path("socket"))
	require(t, cli.node.CopyToContainer(cli.ctx, key, cli.path("api.key"), 0o600))
	cli.run(t, true, "chown", uid, cli.path("api.key"), cli.path("api.dsn"))
	socket := cli.path("socket/local.sock")
	ctx, cancel := context.WithCancel(cli.ctx)
	t.Cleanup(cancel)
	stopped := make(chan int, 1)
	go func() {
		status, _, err := cli.node.Exec(ctx, []string{"timeout", "60s", cli.path("server"), "--role", "api"},
			tcexec.WithUser(uid), tcexec.WithEnv([]string{
				"CODENAME_INSTALLATION_ID=" + installation, "CODENAME_MANAGEMENT_ADDRESS=127.0.0.1:8181",
				"CODENAME_BOOTSTRAP_SOCKET=" + socket, "CODENAME_IDENTITY_KEY_FILE=" + cli.path("api.key"),
				"CODENAME_DATABASE_DSN_FILE=" + cli.path("api.dsn"),
			}))
		if err != nil {
			status = -1
		}
		stopped <- status
	}()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		select {
		case status := <-stopped:
			t.Fatalf("isolated API exited with status %d", status)
		case <-time.After(100 * time.Millisecond):
		}
		status, _, err := cli.node.Exec(ctx, []string{"test", "-S", socket}, tcexec.WithUser("0:0"))
		require(t, err)
		if status == 0 {
			return []string{cli.path("server"), "init", "--first-admin", "--api-uid", uid, "--socket", socket, "--setup-token-file", cli.path("setup-token")}
		}
	}
	t.Fatal("isolated API did not become ready")
	return nil
}

func (cli setupCommandFixture) privateAdminFile(t *testing.T, name string) string {
	t.Helper()
	if mode := cli.run(t, true, "stat", "-c", "%a %u", cli.path(name)); mode != "600 0" {
		t.Fatal("unexpected file mode or owner")
	}
	file, err := cli.node.CopyFileFromContainer(cli.ctx, cli.path(name))
	require(t, err)
	data, err := io.ReadAll(file)
	require(t, file.Close())
	require(t, err)
	defer clear(data)
	return string(data)
}

func readAdminSecret(t *testing.T, cli setupCommandFixture) []byte {
	t.Helper()
	var pending struct{ TotpURI string }
	require(t, json.Unmarshal([]byte(cli.privateAdminFile(t, "setup-token.pending")), &pending))
	uri, err := url.Parse(pending.TotpURI)
	require(t, err)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(uri.Query().Get("secret"))
	require(t, err)
	return secret
}
