package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const fixtureArchive = "private postgres stream"

func TestArchiveScratchCapacity(t *testing.T) {
	for _, tc := range []struct {
		blocks          uint64
		blockSize, size int64
		want            bool
	}{
		{0, 4096, 1, false},
		{1, 4096, 4096, true},
		{1, 4096, 4097, false},
		{2, 4096, 4097, true},
		{math.MaxUint64, 4096, math.MaxInt64, true},
		{math.MaxUint64, 0, 1, false},
	} {
		if got := scratchFits(tc.blocks, tc.blockSize, tc.size); got != tc.want {
			t.Errorf("scratchFits(%d, %d, %d) = %t", tc.blocks, tc.blockSize, tc.size, got)
		}
	}
}

func TestArchiveScratchUnlinkedBeforeWriteAndCloseErrorsPreserved(t *testing.T) {
	a, err := NewArchive(memoryObjects{}, privateDir(t), ObjectSize)
	must(t, err)
	failure := errors.New("archive operation failed")
	err = a.withScratch(func(file *os.File) error {
		if _, err := os.Lstat(file.Name()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a crash could leave a named archive behind: %v", err)
		}
		_, err := file.WriteString(fixtureArchive)
		must(t, err)
		must(t, file.Close())
		return failure
	})
	requireError(t, err, failure)
	requireError(t, err, os.ErrClosed)
}

func TestMain(m *testing.M) {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--no-password" {
		if err := fakePostgres(args); err != nil {
			_, _ = io.WriteString(os.Stderr, "fixture-private-output\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakePostgres(args []string) error {
	last := args[len(args)-1]
	fifo, dump := strings.CutPrefix(last, "--file=")
	root, err := os.OpenRoot(filepath.Dir(fifo))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if dump {
		if !slices.Contains(args, "--no-sync") || !slices.Contains(args, "--role=codename_backup") {
			return ErrPostgres
		}
		out, err := root.OpenFile(filepath.Base(fifo), os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer func() { _ = out.Close() }()
		_, err = io.WriteString(out, fixtureArchive)
		return err
	}
	in, err := root.Open(filepath.Base(fifo))
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	body, err := io.ReadAll(in)
	if err != nil || string(body) != fixtureArchive || !slices.Contains(args, "--role=codename_migrator") || !slices.Contains(args, "--single-transaction") || slices.Contains(args, "--role=codename_backup") {
		return ErrPostgres
	}
	return nil
}

func TestPostgresFixedArchivePipes(t *testing.T) {
	dir := privateDir(t)
	bin := postgresFixtureExecutable(t, dir)
	p, err := NewPostgres(bin, bin, dir, "postgres://backup@localhost/db", "", 8*time.Second)
	must(t, err)
	var dump bytes.Buffer
	must(t, p.Dump(t.Context(), &dump))
	if dump.String() != fixtureArchive {
		t.Fatal("dump did not drain the child pipe")
	}
	must(t, p.Restore(t.Context(), &dump))
	err = p.Restore(t.Context(), strings.NewReader("incomplete"))
	requireError(t, err, ErrPostgres)
	checkCommandFailure(t, err, "pg_restore exit=1 reason=execution")
	_, err = p.ArchivedMigrations(t.Context(), strings.NewReader("incomplete"))
	checkCommandFailure(t, err, "pg_restore (preflight) exit=1 reason=execution")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.Restore(ctx, strings.NewReader(fixtureArchive)); err == nil {
		t.Fatal("cancelled restore succeeded")
	}
	p.restore = "relative-restore"
	requireError(t, p.Restore(t.Context(), strings.NewReader(fixtureArchive)), ErrPostgresConfiguration)
	checkCommandFailure(t, p.Dump(ctx, io.Discard), "pg_dump exit=unknown reason=cancelled")
}

func checkCommandFailure(t *testing.T, err error, want string) {
	t.Helper()
	var diagnostic *PostgresCommandError
	if !errors.Is(err, ErrPostgres) || !errors.As(err, &diagnostic) || !strings.HasPrefix(diagnostic.Error(), want+" ") ||
		strings.Contains(err.Error(), "fixture-private-output") || strings.Contains(err.Error(), "localhost") {
		t.Fatalf("expected %q, got %v", want, err)
	}
}

func postgresFixtureExecutable(t *testing.T, dir string) string {
	t.Helper()
	current, err := os.Executable()
	must(t, err)
	root, err := os.OpenRoot(filepath.Dir(current))
	must(t, err)
	defer func() { _ = root.Close() }()
	binary, err := root.ReadFile(filepath.Base(current))
	must(t, err)
	bin := filepath.Join(dir, "postgres-fixture")
	must(t, os.WriteFile(bin, binary, 0o700))
	return bin
}

func TestPostgresRejectsAmbientAndInlineCredentials(t *testing.T) {
	dir := privateDir(t)
	passfile := filepath.Join(dir, "passfile")
	must(t, os.WriteFile(passfile, nil, 0o600))
	for _, dsn := range []string{
		"postgres://backup:password@localhost/db",
		"postgres://backup@localhost/db?service=personal",
		"postgres://backup@localhost/db?options=-crole%3Dother",
		"postgres://backup@localhost/db?sslmode=verify-full&sslmode=disable",
		"postgres://backup@localhost/db?sslmode=%",
		"https://backup@localhost/db",
		"postgres://backup@localhost/db?host=/var/run/postgresql",
		"postgres://backup@/db?host=relative",
		"postgres://backup@/db?host=/var/run/postgresql,/tmp",
		"postgres://backup@/db",
	} {
		_, err := NewPostgres("", "", dir, dsn, passfile, time.Second)
		requireError(t, err, ErrPostgres)
	}
	dsn, err := postgresConnection("postgres://backup@localhost/db?sslmode=verify-ca", passfile)
	must(t, err)
	if !strings.Contains(dsn, "passfile=") || !strings.Contains(dsn, "sslmode=verify-ca") {
		t.Fatalf("unexpected normalized connection %s", dsn)
	}
	_, err = postgresConnection("postgres://backup@localhost/db", filepath.Join(dir, "missing"))
	requireError(t, err, ErrPostgres)
}

func TestPostgresBundledSocket(t *testing.T) {
	connection, err := postgresConnection("postgresql://backup@/db?host=/var/run/postgresql", "")
	must(t, err)
	parsed, err := url.Parse(connection)
	must(t, err)
	if parsed.Host != "" || parsed.Query().Get("host") != "/var/run/postgresql" {
		t.Fatal("bundled PostgreSQL socket was not preserved")
	}
}

func TestPostgresPreservesPassfileReadFailure(t *testing.T) {
	const passfile = "/proc/self/mem"
	info, err := os.Lstat(passfile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Skip("Linux passfile read failure fixture unavailable")
	}
	_, err = NewPostgres("", "", privateDir(t), "postgres://backup@localhost/db", passfile, time.Second)
	var readErr *os.PathError
	if !errors.As(err, &readErr) || readErr.Op != "read" || !errors.Is(err, ErrPostgres) {
		t.Fatalf("NewPostgres returned %v, want the passfile read failure", err)
	}
}

func TestMigrationCountsRequireCompleteGooseCopy(t *testing.T) {
	const header = "\nCOPY codename_migrations.goose_db_version (id, version_id, is_applied, tstamp) FROM stdin;\n"
	const row = "2\t145\tt\t2026-12-01 00:00:00\n"
	const end = "\\.\n"
	counts := migrationCounts(header + "1\t0\tt\tstamp\n" + row + row + "3\t150\tf\tstamp\n" + end)
	if len(counts) != 1 || counts[145] != 2 {
		t.Fatalf("migration counts = %v", counts)
	}
	for _, sql := range []string{row + end, header + row, header + row + end + header + row + end, header + "1\t145\n" + end,
		header + "1\tbad\tt\tstamp\n" + end, header + "1\t145\t?\tstamp\n" + end} {
		if migrationCounts(sql) != nil {
			t.Fatal("accepted missing, partial, duplicated or malformed COPY data")
		}
	}
}
