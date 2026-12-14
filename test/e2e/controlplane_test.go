//go:build linux && integration

package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit"
)

var databaseRoles = []string{"migrator", "api", "worker", "gateway", "signer", "recovery", "backup"}

type controlPlaneReady struct {
	Installation string            `json:"installation"`
	Origin       string            `json:"origin"`
	SetupToken   string            `json:"setupToken"`
	CA           string            `json:"ca"`
	Socket       string            `json:"socket"`
	Postgres     string            `json:"postgres"`
	Env          map[string]string `json:"env"`
}

type controlPlane struct {
	t            *testing.T
	ctx          context.Context
	admin        *pgx.Conn
	installation work.ID
	org          string
	// adminDSN and apiDSN follow PostgreSQL across restarts; dsnFile is what the API process reads at start.
	adminDSN, apiDSN, dsnFile string
	workerDSN, migratorDSN    string
	lock                      pgx.Tx
}

type seededApp struct {
	ID          string `json:"id"`
	Project     string `json:"project"`
	Environment string `json:"environment"`
	Revision    string `json:"revision"`
	Placement   string `json:"placement"`
	Service     string `json:"service"`
	Server      string `json:"server"`
	Target      string `json:"target"`
	Agent       string `json:"agent"`
	Group       string `json:"group"`
	Plan        string `json:"plan"`
	Operation   string `json:"operation"`
	Registry    string `json:"registry"`
}

// startControlPlane provisions PostgreSQL with the shipped roles and migrations, one installation, its setup token
// and the files the API role reads, and returns what the API role needs in its environment.
func startControlPlane(t *testing.T, ctx context.Context, dir string) (*controlPlane, controlPlaneReady) {
	t.Helper()
	_, adminDSN := testkit.Postgres(t)
	admin := openDB(t, ctx, adminDSN)
	root := repositoryRoot(t)
	dsns := provisionRoles(t, ctx, admin, adminDSN, root)
	applyMigrations(t, ctx, dsns["migrator"], root)

	reserved, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	require(t, err)
	address := reserved.Addr().String()
	require(t, reserved.Close())
	plane := &controlPlane{t: t, ctx: ctx, admin: admin, installation: newWorkID(t), adminDSN: adminDSN, apiDSN: dsns["api"],
		workerDSN: dsns["worker"], migratorDSN: dsns["migrator"]}
	t.Cleanup(func() {
		if plane.lock != nil {
			_ = plane.lock.Conn().Close(context.WithoutCancel(ctx))
		}
	})
	ready := controlPlaneReady{Installation: plane.installation.String(), Origin: "https://" + address,
		CA: filepath.Join(dir, "ca.pem"), Socket: filepath.Join(dir, "bootstrap.sock")}
	_, err = admin.Exec(ctx, `INSERT INTO codename.installations(id, access_profile, isolation_profile, management_origin)
VALUES ($1,'local','standard',$2)`, ready.Installation, ready.Origin)
	require(t, err)
	key := make([]byte, 32)
	_, err = rand.Read(key)
	require(t, err)
	ready.SetupToken = issueSetupToken(t, ctx, dsns["recovery"], plane.installation, key)
	ready.Env = writeAPIFiles(t, dir, key, dsns["api"], net.IPv4(127, 0, 0, 1))
	clear(key)
	ready.Env["CODENAME_INSTALLATION_ID"] = ready.Installation
	ready.Env["CODENAME_MANAGEMENT_ADDRESS"] = address
	ready.Env["CODENAME_BOOTSTRAP_SOCKET"] = ready.Socket
	plane.dsnFile = ready.Env["CODENAME_DATABASE_DSN_FILE"]
	parsed, err := url.Parse(adminDSN)
	require(t, err)
	ready.Postgres = parsed.Host
	return plane, ready
}

// owner loads the installation owner's organization once.
func (p *controlPlane) owner() error {
	if p.org != "" {
		return nil
	}
	return p.admin.QueryRow(p.ctx, "SELECT org_id::text FROM codename.installation_owners WHERE installation_id=$1",
		p.installation.String()).Scan(&p.org)
}

func repositoryRoot(t *testing.T) *os.Root {
	t.Helper()
	dir, err := os.Getwd()
	require(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "db", "roles.sql")); err == nil {
			root, err := os.OpenRoot(dir)
			require(t, err)
			t.Cleanup(func() { _ = root.Close() })
			return root
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repository root with db/roles.sql not found")
		}
		dir = parent
	}
}

func newWorkID(t *testing.T) work.ID {
	t.Helper()
	value, err := (id.Random{}).New()
	require(t, err)
	return value
}

func provisionRoles(t *testing.T, ctx context.Context, admin *pgx.Conn, adminDSN string, root *os.Root) map[string]string {
	t.Helper()
	var version int
	require(t, admin.QueryRow(ctx, "SELECT current_setting('server_version_num')::int").Scan(&version))
	if version != 180007 {
		t.Fatalf("PostgreSQL version = %d; want 180007", version)
	}
	base, err := url.Parse(adminDSN)
	require(t, err)
	database := pgx.Identifier{admin.Config().Database}.Sanitize()
	// The installation blueprint: base roles, the migrator's database grant and the new-install schemas.
	execSQL(t, ctx, admin, testkit.PostgresInstallSQL(t, filepath.Join(root.Name(), "db"), admin.Config().Database))
	execSQL(t, ctx, admin, "REVOKE CONNECT, TEMP ON DATABASE "+database+" FROM PUBLIC; REVOKE CREATE ON SCHEMA public FROM PUBLIC;")
	dsns := make(map[string]string, len(databaseRoles))
	for _, role := range databaseRoles {
		login := pgx.Identifier{role + "_login"}.Sanitize()
		password := rand.Text()
		execSQL(t, ctx, admin, fmt.Sprintf(
			"CREATE ROLE %s LOGIN NOINHERIT PASSWORD '%s'; GRANT %s TO %s WITH INHERIT FALSE, SET TRUE; "+
				"GRANT CONNECT ON DATABASE %s TO %s; ALTER ROLE %s IN DATABASE %s SET search_path TO pg_catalog,codename;",
			login, password, pgx.Identifier{"codename_" + role}.Sanitize(), login, database, login, login, database))
		dsn := *base
		dsn.User = url.UserPassword(role+"_login", password)
		dsns[role] = dsn.String()
	}
	return dsns
}

// applyMigrations runs each goose Up section in one transaction as codename_migrator.
func applyMigrations(t *testing.T, ctx context.Context, dsn string, root *os.Root) {
	t.Helper()
	config, err := pgx.ParseConfig(dsn)
	require(t, err)
	config.RuntimeParams["options"] = "-crole=codename_migrator"
	conn, err := pgx.ConnectConfig(ctx, config)
	require(t, err)
	defer func() { require(t, conn.Close(context.WithoutCancel(ctx))) }()
	files, err := fs.Glob(root.FS(), "db/migrations/*.sql")
	require(t, err)
	slices.Sort(files)
	if len(files) == 0 {
		t.Fatal("no migrations found")
	}
	for _, file := range files {
		source, err := root.ReadFile(file)
		require(t, err)
		body, untransacted := strings.CutPrefix(string(source), "-- +goose NO TRANSACTION\n")
		up, found := strings.CutPrefix(body, "-- +goose Up\n")
		up, _, down := strings.Cut(up, "\n-- +goose Down")
		if !found || !down {
			t.Fatalf("%s has no goose Up/Down sections", filepath.Base(file))
		}
		if untransacted {
			// As goose does, each statement runs on its own outside a transaction (CREATE INDEX CONCURRENTLY).
			for _, statement := range gooseStatements(up) {
				if _, err := conn.PgConn().Exec(ctx, statement).ReadAll(); err != nil {
					t.Fatalf("%s: %v", filepath.Base(file), err)
				}
			}
			continue
		}
		tx, err := conn.Begin(ctx)
		require(t, err)
		if _, err := tx.Conn().PgConn().Exec(ctx, up).ReadAll(); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatalf("%s: %v", filepath.Base(file), err)
		}
		require(t, tx.Commit(ctx))
	}
}

// gooseStatements splits a migration section the way goose does: a StatementBegin/StatementEnd block is one statement
// and elsewhere a statement ends at a line ending in a semicolon. Comment-only lines never end a statement.
func gooseStatements(section string) []string {
	var statements []string
	var current strings.Builder
	flush := func() {
		statement := current.String()
		current.Reset()
		for line := range strings.Lines(statement) {
			if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "--") {
				statements = append(statements, statement)
				return
			}
		}
	}
	block := false
	for line := range strings.Lines(section) {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "-- +goose StatementBegin"):
			flush()
			block = true
		case strings.HasPrefix(trimmed, "-- +goose StatementEnd"):
			flush()
			block = false
		case strings.HasPrefix(trimmed, "-- +goose"):
		default:
			current.WriteString(line)
			if !block && !strings.HasPrefix(trimmed, "--") && strings.HasSuffix(trimmed, ";") {
				flush()
			}
		}
	}
	flush()
	return statements
}

func execSQL(t *testing.T, ctx context.Context, conn *pgx.Conn, sql string) {
	t.Helper()
	_, err := conn.PgConn().Exec(ctx, sql).ReadAll()
	require(t, err)
}

func issueSetupToken(t *testing.T, ctx context.Context, dsn string, installation work.ID, data []byte) string {
	t.Helper()
	store, err := postgres.Open(ctx, dsn, postgres.Recovery, 1)
	require(t, err)
	defer store.Close()
	key := secretvalue.New(data)
	defer key.Destroy()
	rows, err := postgres.NewIdentityStore(store, installation, key)
	require(t, err)
	service, err := identity.New(rows, clock.Real{}, id.Random{}, installation, key)
	require(t, err)
	subject, err := model.NewSubject(model.SubjectID(installation), model.SubjectHuman)
	require(t, err)
	operator, err := model.NewInstallAction(installation, subject, model.InstallBootstrap)
	require(t, err)
	value, err := service.IssueBootstrapToken(ports.WithRequestID(ctx, model.RequestID(newWorkID(t))), operator)
	require(t, err)
	defer value.Destroy()
	var token string
	require(t, value.Reveal(func(raw []byte) error { token = string(raw); return nil }))
	return token
}

// writeAPIFiles stores the identity key, the scoped DSN and a certificate for the management address that the CLI
// trusts as its CA. With an empty DSN it leaves the DSN file to the caller.
func writeAPIFiles(t *testing.T, dir string, key []byte, dsn string, address net.IP) map[string]string {
	t.Helper()
	signer, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require(t, err)
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	require(t, err)
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: address.String()},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true,
		IPAddresses: []net.IP{address},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &signer.PublicKey, signer)
	require(t, err)
	private, err := x509.MarshalPKCS8PrivateKey(signer)
	require(t, err)
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	files := map[string][]byte{
		"identity.key": key, "tls.crt": certificate, "ca.pem": certificate,
		"tls.key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}),
	}
	env := map[string]string{
		"CODENAME_IDENTITY_KEY_FILE":          filepath.Join(dir, "identity.key"),
		"CODENAME_MANAGEMENT_CERT_FILE":       filepath.Join(dir, "tls.crt"),
		"CODENAME_MANAGEMENT_KEY_FILE":        filepath.Join(dir, "tls.key"),
		"CODENAME_MANAGEMENT_TLS_TERMINATION": "local",
	}
	if dsn != "" {
		files["database.dsn"] = []byte(dsn)
		env["CODENAME_DATABASE_DSN_FILE"] = filepath.Join(dir, "database.dsn")
	}
	for name, data := range files {
		require(t, os.WriteFile(filepath.Join(dir, name), data, 0o600))
	}
	clear(private)
	return env
}
