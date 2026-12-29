package docker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/moby/moby/client"
)

var (
	ErrDatabaseBackup  = errors.New("catalog PostgreSQL backup tool failed")
	ErrDatabaseCleanup = errors.New("check the private PostgreSQL staging database")
)

type postgresTool func(context.Context, []string, io.Reader, io.Writer) error

// No shell, host database client, connection string, password or user-chosen
// executable crosses the Docker boundary. The catalog's local Unix socket
// and the same restricted workload user are used for every tool invocation.
func pgCommand(name string, args ...string) []string {
	return append([]string{"/usr/lib/postgresql/18/bin/" + name, "--no-password", "--host=/var/run/postgresql", "--port=" + strconv.Itoa(managedpg.Port), "--username=" + managedpg.Role}, args...)
}

func (b *BackupWorkload) pgTool(ctx context.Context, cmd []string, in io.Reader, out io.Writer) error {
	if b.lock == nil || b.origin.Database == "" || b.containerID == "" {
		return policy()
	}
	engine := b.snapshot.executor.engine
	job, err := engine.ExecCreate(ctx, b.containerID, client.ExecCreateOptions{
		Cmd: cmd, User: backupUser(), AttachStdin: in != nil, AttachStdout: true, AttachStderr: true,
	})
	if err != nil || job.ID == "" {
		return ErrDatabaseBackup
	}
	stream, err := engine.ExecAttach(ctx, job.ID, client.ExecAttachOptions{})
	if err != nil {
		return ErrDatabaseBackup
	}
	defer stream.Close()
	stop := context.AfterFunc(ctx, stream.Close)
	defer stop()
	if err = pgTransfer(stream, in, out); err != nil {
		return err
	}
	status, err := engine.ExecInspect(ctx, job.ID, client.ExecInspectOptions{})
	if err != nil || ctx.Err() != nil || status.ID != job.ID || status.ContainerID != b.containerID || status.Running || status.ExitCode != 0 {
		return ErrDatabaseBackup
	}
	return nil
}

func pgTransfer(stream client.ExecAttachResult, in io.Reader, out io.Writer) error {
	if in == nil {
		return pgOutput(stream.Reader, out)
	}
	sent := make(chan error, 1)
	go func() {
		_, err := io.Copy(stream.Conn, in)
		if err == nil {
			err = stream.CloseWrite()
		}
		if err != nil {
			stream.Close()
		}
		sent <- err
	}()
	err := pgOutput(stream.Reader, out)
	if err != nil {
		stream.Close()
	}
	if <-sent != nil {
		return ErrDatabaseBackup
	}
	return err
}

// Reuse the bounded Docker multiplex decoder. A partial frame is an error.
// Tool stderr can contain private data and is never emitted or archived.
func pgOutput(source *bufio.Reader, out io.Writer) error {
	var streams [2]bytes.Buffer
	for {
		channel, _, err := readLogFrame(source, &streams)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrDatabaseBackup
		}
		data := streams[channel].Bytes()
		if channel == 0 {
			n, writeErr := out.Write(data)
			if writeErr != nil {
				return writeErr
			}
			if n != len(data) {
				return io.ErrShortWrite
			}
		}
		clear(data)
		streams[channel].Reset()
	}
}

func (b *BackupWorkload) Dump(ctx context.Context, out io.Writer) error {
	if b.lock == nil || !work.ValidBackupDatabase(b.origin.Database) {
		return policy()
	}
	sink := &pgDumpWriter{dst: out}
	err := b.pgTool(ctx, pgCommand("pg_dump", "--format=custom", "--no-owner", "--no-privileges", "--no-tablespaces", "--dbname="+b.origin.Database), nil, sink)
	if err != nil {
		return err
	}
	if !sink.started {
		return ErrDatabaseBackup
	}
	return nil
}

type pgDumpWriter struct {
	dst     io.Writer
	header  []byte
	started bool
}

func (w *pgDumpWriter) Write(p []byte) (int, error) {
	if !w.started {
		w.header = append(w.header, p[:min(len(p), len("PGDMP")-len(w.header))]...)
		if !bytes.HasPrefix([]byte("PGDMP"), w.header) {
			return 0, ErrDatabaseBackup
		}
		w.started = len(w.header) == len("PGDMP")
	}
	return w.dst.Write(p)
}

// VerifyDatabase validates the custom-archive header after the archive
// codec's complete authentication pass. Restore additionally runs pg_restore
// over a separate stream before creating any database.
func VerifyDatabase(r io.Reader) error {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil || string(head[:]) != "PGDMP" {
		return ErrDatabaseBackup
	}
	_, err := io.Copy(io.Discard, r)
	return err
}

type DatabaseRestore struct {
	run  postgresTool
	name string
}

func (b *BackupWorkload) NewDatabaseRestore(source work.BackupOrigin, name string) (*DatabaseRestore, error) {
	if b.lock == nil || !b.permits(source) || source.Database == "" || b.origin.Database == "" || source.Image != b.origin.Image ||
		!work.ValidBackupDatabase(name) || name == managedpg.Role || name == source.Database || name == b.origin.Database {
		return nil, policy()
	}
	return &DatabaseRestore{run: b.pgTool, name: name}, nil
}

func (b *BackupWorkload) permits(source work.BackupOrigin) bool {
	return source.Valid() && source.Installation == b.origin.Installation && source.Organization == b.origin.Organization &&
		source.Environment == b.origin.Environment
}

func (r *DatabaseRestore) PreflightRestore(ctx context.Context, src io.Reader) error {
	var existing bytes.Buffer
	query := "SELECT 1 FROM pg_database WHERE datname='" + r.name + "'"
	if err := r.run(ctx, pgCommand("psql", "--no-psqlrc", "--set=ON_ERROR_STOP=1", "--dbname=postgres", "--tuples-only", "--no-align", "--command="+query), nil, &existing); err != nil {
		return err
	}
	if existing.Len() != 0 {
		return conflict()
	}
	return r.run(ctx, []string{"/usr/lib/postgresql/18/bin/pg_restore", "--exit-on-error", "--file=/dev/null", "--no-owner", "--no-privileges", "--no-tablespaces"}, src, io.Discard)
}

// Create exclusively under an unpredictable name. A single transaction
// loads the complete archive. The rename publishes it only if the final
// name is still free. No failure path ever drops the requested name.
func (r *DatabaseRestore) Restore(ctx context.Context, src io.Reader) (result error) {
	tmp := "cn_restore_" + strings.ToLower(rand.Text())
	if err := r.run(ctx, pgCommand("createdb", "--template=template0", tmp), nil, io.Discard); err != nil {
		return err
	}
	defer func() {
		if result == nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := r.run(cleanup, pgCommand("dropdb", "--force", tmp), nil, io.Discard); err != nil {
			result = errors.Join(result, ErrDatabaseCleanup)
		}
	}()
	cmd := pgCommand("pg_restore", "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges", "--no-tablespaces", "--dbname="+tmp)
	if err := r.run(ctx, cmd, src, io.Discard); err != nil {
		return err
	}
	if _, err := io.CopyN(io.Discard, src, 1); !errors.Is(err, io.EOF) {
		return ErrDatabaseBackup
	}
	if err := r.run(ctx, pgCommand("psql", "--no-psqlrc", "--set=ON_ERROR_STOP=1", "--dbname="+tmp, "--command=SELECT 1"), nil, io.Discard); err != nil {
		return err
	}
	rename := "ALTER DATABASE \"" + tmp + "\" RENAME TO \"" + r.name + "\""
	return r.run(ctx, pgCommand("psql", "--no-psqlrc", "--set=ON_ERROR_STOP=1", "--dbname=postgres", "--command="+rename), nil, io.Discard)
}
