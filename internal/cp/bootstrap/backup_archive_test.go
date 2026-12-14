//go:build linux

package bootstrap

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/backup"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestBackupArchiveCredentialBindsApprovedVersion(t *testing.T) {
	const encoded = `{"installation":"01000000-0000-0000-0000-000000000000","organization":"02000000-0000-0000-0000-000000000000",
	  "destination":"03000000-0000-0000-0000-000000000000","credential_version":"04000000-0000-0000-0000-000000000000",
	  "endpoint":"https://s3.example.test","bucket":"archive-bucket","prefix":"archives",
	  "region":"us-east-1","access_key_id":"archive-id","secret_key":"fixture-only"}`
	var root backupArchiveCredential
	if err := jsonv2.Unmarshal([]byte(encoded), &root, jsonv2.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if root.Credential != (work.ID{4}) || root.AccessKeyID != "archive-id" {
		t.Fatal("root credential omitted the version or the scoped storage identity")
	}
	request := ports.BackupArchiveRequest{Operation: work.ID{5}}
	want, err := root.proof(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*backupArchiveCredential){
		func(key *backupArchiveCredential) { key.Credential[0]++ },
		func(key *backupArchiveCredential) { key.SecretKey = "another-key" },
		func(key *backupArchiveCredential) { key.Bucket = "another-bucket" },
	} {
		other := root
		change(&other)
		got, err := other.proof(request)
		if err != nil || got == want {
			t.Fatal("a different credential version or scope reused the proof")
		}
	}
	request.Operation[0]++
	got, err := root.proof(request)
	if err != nil || got == want {
		t.Fatal("a different operation reused the credential proof")
	}
}

func TestBackupVerificationClassifiesIntegritySeparatelyFromTransientFailure(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want errcode.Code
	}{
		{backup.ErrManifest, errcode.BACKUP001},
		{backup.ErrArchiveSize, errcode.REQ006},
		{fmt.Errorf("wrapped: %w", backup.ErrIntegrity), errcode.BACKUP001},
		{errors.New("temporary storage failure"), errcode.WORK002},
		{&os.PathError{Op: "read", Path: "archive", Err: errors.New("fixture disk I/O failure")}, errcode.PLATFORM001},
		{errors.Join(backup.ErrObjectRead, &os.PathError{Op: "read", Path: "remote", Err: errors.New("fixture disk I/O failure")}), errcode.WORK002},
	} {
		if got := verificationFailure(tc.err); errcode.Of(got) != tc.want {
			t.Errorf("%v classified as %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestArchiveCapacityAdviceDoesNotReportCorruption(t *testing.T) {
	for _, tc := range []struct {
		cause error
		code  errcode.Code
		hint  string
	}{
		{backup.ErrArchiveSize, errcode.REQ006, "--max-bytes"},
		{backup.ErrScratchSpace, errcode.PLATFORM001, "여유 공간"},
		{&os.PathError{Op: "write", Path: "private-path", Err: backup.ErrScratchSpace}, errcode.PLATFORM001, "할당량"},
	} {
		err := verificationFailure(tc.cause)
		var output bytes.Buffer
		entry, _ := errcode.Lookup(tc.code)
		if status := reportRestoreError(&output, err); status != entry.CLIExit || !errors.Is(err, tc.code) ||
			!bytes.Contains(output.Bytes(), []byte(tc.hint)) || bytes.Contains(output.Bytes(), []byte("private-path")) {
			t.Errorf("failure %v returned %d, %q", tc.cause, status, output.String())
		}
	}
}

func TestRestoreReportsCredentialCleanupFailure(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "occupied")
	if err := os.WriteFile(parent, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "staged")
	err := discardStagedCredentials(path, errcode.REQ006)
	var cleanup *credentialCleanupError
	if !errors.Is(err, errcode.REQ006) || !errors.As(err, &cleanup) || cleanup.directory != path {
		t.Fatalf("lost original or cleanup failure: %v", err)
	}
	var output bytes.Buffer
	entry, _ := errcode.Lookup(errcode.PLATFORM001)
	if exit := reportRestoreError(&output, err); exit != entry.CLIExit || !bytes.Contains(output.Bytes(), []byte(path)) {
		t.Fatalf("operator could not locate staged credentials: exit %d, %q", exit, output.String())
	}
	if err := discardStagedCredentials(dir, errcode.REQ006); !errors.Is(err, errcode.REQ006) || errors.As(err, &cleanup) {
		t.Fatalf("successful cleanup changed restore failure: %v", err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged directory remains: %v", err)
	}
}

func TestCheckpointKeyDirectoryErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  errcode.Code
	}{
		{os.ErrNotExist, errcode.REQ006},
		{os.ErrPermission, errcode.REQ006},
		{os.ErrInvalid, errcode.REQ006},
		{errors.New("fixture disk I/O failure"), errcode.PLATFORM001},
	} {
		failure := &os.PathError{Op: "lstat", Path: checkpointKeysPath, Err: tc.cause}
		err := localKeyRestoreFailure(failure)
		var output bytes.Buffer
		entry, _ := errcode.Lookup(tc.want)
		if status := reportCheckpointError(&output, err); status != entry.CLIExit || output.String() != tc.want.Error()+"\n" {
			t.Errorf("%v returned %d, %q, want %v and exit %d", failure, status, output.String(), tc.want, entry.CLIExit)
		}
	}
}

func TestBackupProtectedPathRejectsNonDirectoryParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(parent, []byte("fixture"), 0o400); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "child")
	_, protectedErr := readSecretKeyFile(path, os.Geteuid(), 4096)
	_, apiErr := readPrivateAPISecret(path, 4096)
	for _, err := range []error{protectedErr, apiErr} {
		if got := errcode.Of(localKeyRestoreFailure(err)); got != errcode.REQ006 {
			t.Errorf("protected reader returned %v, classified as %v", err, got)
		}
	}
}

func TestBackupClassifiesLocalToolConfigurationIO(t *testing.T) {
	for _, test := range []struct {
		err  error
		want errcode.Code
	}{
		{backup.ErrPostgresConfiguration, errcode.REQ006},
		{backup.ErrPostgresInputIO, errcode.PLATFORM001},
		{&os.PathError{Op: "lstat", Path: "passfile", Err: errors.New("fixture read error")}, errcode.PLATFORM001},
		{&os.PathError{Op: "lstat", Path: "passfile", Err: os.ErrInvalid}, errcode.REQ006},
	} {
		err := errors.Join(backup.ErrPostgresConfiguration, test.err)
		if got := errcode.Of(verificationFailure(err)); got != test.want {
			t.Errorf("verificationFailure(%v) = %v, want %v", err, got, test.want)
		}
	}
}

func TestCheckpointSeedRejectsSymbolicLinkAsInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checkpoint.seed")
	if err := os.Symlink("unused", path); err != nil {
		t.Fatal(err)
	}
	_, err := readCheckpointSignerSeed(path, os.Geteuid())
	if errors.Is(err, errSecretKeyIO) || errcode.Of(localKeyRestoreFailure(err)) != errcode.REQ006 {
		t.Fatalf("symbolic link returned %v, want invalid input", err)
	}
}

func TestBackupAndRestoreShareArchiveSizeLimit(t *testing.T) {
	common := []string{"--socket", "/socket", "--worker-uid", "1000", "--backup-credential-file", "/credential",
		"--scratch", "/scratch", "--dsn-file", "/dsn", "--postgres-tool", "/tool"}
	run := append([]string{"run", "--recipient", "recipient", "--signing-key-file", "/key"}, common...)
	verify := append([]string{"verify", "--read-credential-file", "/reader", "--recovery-key-file", "/identity",
		"--verification-key-file", "/public"}, common...)
	restore := []string{"--from", "digest", "--recovery-kit", "/kit", "--storage-file", "/storage",
		"--dsn-file", "/dsn", "--postgres-tool", "/tool", "--scratch", "/scratch", "--db-logins-file", "/logins"}
	for _, tc := range []struct {
		flag []string
		want int64
	}{
		{nil, 32 << 30},
		{[]string{"--max-bytes", "42949672960"}, 40 << 30},
		{[]string{"--max-bytes", "0"}, 0},
		{[]string{"--max-bytes", "-1"}, 0},
		{[]string{"--max-bytes", "9223372036854775808"}, 0},
	} {
		check := func(command string, limit int64, err error) {
			t.Helper()
			if (err == nil) != (tc.want > 0) || limit != tc.want {
				t.Fatalf("%s %v: got %d, %v, want %d", command, tc.flag, limit, err, tc.want)
			}
		}
		for _, args := range [][]string{run, verify} {
			input, err := parseArchiveCommand(append(args, tc.flag...))
			check(args[0], input.maxBytes, err)
		}
		input, err := parseRestoreStart(append(restore, tc.flag...))
		check("restore", input.maxBytes, err)
	}
}
