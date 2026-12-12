package cpipc

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

func TestBackupArchiveReadinessRejectsStaleSocket(t *testing.T) {
	base := filepath.Join(t.TempDir(), "backup")
	if err := os.Chmod(filepath.Dir(base), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, verify := range []bool{false, true} {
		path := BackupArchiveSocket(base, verify)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		listener.SetUnlinkOnClose(false)
		if ready := BackupArchiveReady(t.Context(), base, verify); ready != (os.Geteuid() == 0) {
			t.Errorf("live executor readiness = %t for uid %d", ready, os.Geteuid())
		}
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		if BackupArchiveReady(t.Context(), base, verify) {
			t.Fatal("worker would start a job for an abandoned socket")
		}
		if os.Geteuid() != 0 {
			continue
		}
		// The replacement executor should bind and wait for a request.
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		err = ServeBackupArchive(ctx, path, 1001, func(context.Context, ports.BackupArchiveRequest) (ports.BackupArchiveResult, error) {
			t.Error("an abandoned socket triggered an archive operation")
			return ports.BackupArchiveResult{}, ErrDenied
		})
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stale socket prevented executor restart: %v", err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("restarted executor left socket behind: %v", err)
		}
	}
}

func TestBackupPreflightCauseStaysWithLocalExecutor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "archive.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	uid := uint32(os.Geteuid())
	reason := errors.New("local preflight reason fixture")
	result := make(chan error, 1)
	go func() {
		conn, err := listener.AcceptUnix()
		if err == nil {
			_, err = archiveCall(ctx, conn, uid, func(context.Context, ports.BackupArchiveRequest) (ports.BackupArchiveResult, error) {
				return ports.BackupArchiveResult{}, errcode.New(errcode.BACKUP001, reason)
			}, time.Now().Add(backupArchiveWait))
		}
		result <- err
	}()
	input := ports.BackupArchiveRequest{
		Installation: ports.ID{1}, Organization: ports.ID{2}, Operation: ports.ID{3},
		Destination: ports.ID{4}, Credential: ports.ID{5}, CredentialProof: ports.Digest{1},
		Artifact: ports.Digest{2}, Manifest: ports.Digest{3},
	}
	_, err = call[ports.BackupArchiveRequest, ports.BackupArchiveResult](ctx, Endpoint{Path: path, PeerUID: uid}, backupArchiveCall, input)
	if !errors.Is(err, errcode.BACKUP001) || errors.Is(err, reason) {
		t.Errorf("IPC caller received %v, want only %v", err, errcode.BACKUP001)
	}
	select {
	case err := <-result:
		if !errors.Is(err, errcode.BACKUP001) || !errors.Is(err, reason) {
			t.Fatalf("local executor lost the preflight cause: %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestBackupArchiveAdmissionDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admission.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	uid := uint32(os.Geteuid())
	deadline, _ := ctx.Deadline()
	observed := make(chan time.Time, 1)
	execute := func(job context.Context, _ ports.BackupArchiveRequest) (ports.BackupArchiveResult, error) {
		limit, _ := job.Deadline()
		observed <- limit
		return ports.BackupArchiveResult{}, nil
	}
	if err := awaitArchiveRequest(ctx, listener, uid, execute, time.Now().Add(-time.Second)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired admission returned %v", err)
	}
	// An admitted job can outlive admission, but never the caller.
	admitUntil := time.Now().Add(3 * time.Second)
	done := make(chan error, 1)
	go func() {
		done <- awaitArchiveRequest(ctx, listener, uid, execute, admitUntil)
	}()
	input := ports.BackupArchiveRequest{
		Installation: ports.ID{1}, Organization: ports.ID{2}, Operation: ports.ID{3},
		Destination: ports.ID{4}, Credential: ports.ID{5}, CredentialProof: ports.Digest{1},
		Artifact: ports.Digest{2}, Manifest: ports.Digest{3},
	}
	if _, err := call[ports.BackupArchiveRequest, ports.BackupArchiveResult](ctx, Endpoint{Path: path, PeerUID: uid}, backupArchiveCall, input); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case limit := <-observed:
		if !limit.Equal(deadline) || !limit.After(admitUntil) {
			t.Fatalf("job deadline = %v, want parent %v after admission %v", limit, deadline, admitUntil)
		}
	default:
		t.Fatal("archive executor was not called")
	}
}
