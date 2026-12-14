package cpipc

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

const (
	BackupArchiveBudget = 18 * time.Minute
	backupArchiveWait   = 30 * time.Minute
	backupArchiveCall   = "/v1/backup-archive/execute"
)

// NewBackupArchiveClient authenticates the transient local root executor.
func NewBackupArchiveClient(path string) (ports.BackupArchiveExecutor, error) {
	if !backupArchivePath(path) || os.Geteuid() <= 0 {
		return nil, ErrConfig
	}
	return func(ctx context.Context, input ports.BackupArchiveRequest) (ports.BackupArchiveResult, error) {
		if !input.Valid() {
			return ports.BackupArchiveResult{}, ErrDenied
		}
		return callWithBudget[ports.BackupArchiveRequest, ports.BackupArchiveResult](ctx, Endpoint{Path: BackupArchiveSocket(path, input.Artifact != (ports.Digest{}))},
			backupArchiveCall, input, BackupArchiveBudget)
	}, nil
}

func BackupArchiveSocket(path string, verify bool) string {
	if verify {
		return path + ".verify"
	}
	return path + ".create"
}

// BackupArchiveReady checks for a live executor before the worker records a
// start. Closing without a request leaves the one-shot executor available.
func BackupArchiveReady(ctx context.Context, path string, verify bool) bool {
	if !backupArchivePath(path) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, callDeadline)
	defer cancel()
	conn, err := dialPeer(ctx, BackupArchiveSocket(path, verify), 0)
	if err != nil {
		return false
	}
	return conn.Close() == nil
}

func backupArchivePath(path string) bool {
	return runtime.GOOS == "linux" && filepath.IsAbs(path) && filepath.Clean(path) == path
}

// ServeBackupArchive executes at most one authorized call, with a root-only
// process lifetime and an authenticated worker UID.
func ServeBackupArchive(parent context.Context, path string, workerUID uint32, execute ports.BackupArchiveExecutor) error {
	if !backupArchivePath(path) || os.Geteuid() != 0 || workerUID == 0 || execute == nil ||
		!ownedSocketDirectory(filepath.Dir(path)) {
		return errcode.New(errcode.REQ006, ErrConfig)
	}
	listener, err := bindSocket(parent, path)
	if err != nil {
		return errcode.New(errcode.PLATFORM001, ErrUnavailable)
	}
	defer func() { _ = listener.Close() }()
	if err := os.Chmod(path, 0o660); err != nil {
		return errcode.New(errcode.PLATFORM001, ErrUnavailable)
	}
	return awaitArchiveRequest(parent, listener, workerUID, execute, time.Now().Add(backupArchiveWait))
}

// Readiness probes and rejected requests never extend the admission window.
// Once a job arrives it has its own budget, bounded by the caller's context.
func awaitArchiveRequest(parent context.Context, listener *net.UnixListener, workerUID uint32,
	execute ports.BackupArchiveExecutor, admitUntil time.Time,
) error {
	if err := listener.SetDeadline(admitUntil); err != nil {
		return ErrUnavailable
	}
	stop := context.AfterFunc(parent, func() { _ = listener.Close() })
	defer stop()
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if parent.Err() != nil {
				return parent.Err()
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return context.DeadlineExceeded
			}
			return ErrUnavailable
		}
		done, err := archiveCall(parent, conn, workerUID, execute, admitUntil)
		if done {
			return err
		}
	}
}

func archiveCall(parent context.Context, conn *net.UnixConn, workerUID uint32,
	execute ports.BackupArchiveExecutor, admitUntil time.Time,
) (bool, error) {
	defer func() { _ = conn.Close() }()
	stopRead := context.AfterFunc(parent, func() { _ = conn.Close() })
	defer stopRead()
	if !matchesPeer(conn, workerUID) {
		return false, ErrDenied
	}
	deadline := time.Now().Add(callDeadline)
	if admitUntil.Before(deadline) {
		deadline = admitUntil
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return false, err
	}
	frame, err := readFrame[request](conn)
	if err != nil || frame.Method != backupArchiveCall {
		return false, ErrDenied
	}
	input, err := decode[ports.BackupArchiveRequest](frame.Body)
	if err != nil || !input.Valid() {
		return false, ErrDenied
	}
	if err := parent.Err(); err != nil {
		return true, err
	}
	if !time.Now().Before(admitUntil) {
		return true, context.DeadlineExceeded
	}
	stopRead()
	return executeArchiveCall(parent, conn, frame, execute)
}

func executeArchiveCall(parent context.Context, conn *net.UnixConn, frame request, execute ports.BackupArchiveExecutor) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, BackupArchiveBudget)
	defer cancel()
	if err := bindDeadline(ctx, conn); err != nil {
		return false, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// Transport loss cancels a running dump or isolated restore.
	go func() {
		var buf [1]byte
		_, _ = conn.Read(buf[:])
		cancel()
	}()
	value, err := procedure(execute)(ctx, frame.Body)
	if errors.Is(err, ErrDenied) {
		_ = writeFrame(conn, reply{Status: "denied"})
		return false, err
	}
	if err != nil {
		if errors.Is(err, errcode.WORK002) || errors.Is(err, errcode.REQ006) ||
			errors.Is(err, errcode.PLATFORM001) || errors.Is(err, errcode.PLATFORM002) {
			// Local setup and I/O failures leave the backup's integrity unverified.
			return true, errors.Join(err, writeFrame(conn, reply{Status: "backup-unverified"}))
		}
		// The wire reply carries only the classification. The local operator can
		// still receive fixed preflight guidance from the original coded error.
		if !errors.Is(err, errcode.BACKUP001) {
			err = errcode.BACKUP001
		}
		return true, errors.Join(err, writeFrame(conn, reply{Status: "backup-failed"}))
	}
	return true, writeFrame(conn, reply{Body: value})
}
