package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

type backupJournal struct{ applied runtime.AppliedResource }

func (j backupJournal) LastApplied(context.Context, work.ID) (runtime.AppliedResource, error) {
	return j.applied, nil
}

func TestBackupOwnerBindsRunningWriterToJournal(t *testing.T) {
	input := testPlacement()
	labels := containerLabels(input)
	item := container.InspectResponse{ID: "current", Name: "/" + containerName(input), Image: "image",
		State:      &container.State{Status: container.StateRunning, Running: true},
		HostConfig: &container.HostConfig{ReadonlyRootfs: true, RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled}},
		Config:     &container.Config{Labels: labels, User: backupUser()},
		Mounts:     []container.MountPoint{{Type: mount.TypeVolume, Name: volumeName(sourceClaim), Destination: "/data", RW: true}},
	}
	list := exchange{method: http.MethodGet, path: "/containers/json", status: 200, body: jsonBody(t, []map[string]any{{"Id": item.ID, "State": "running", "Labels": labels}})}
	inspect := exchange{method: http.MethodGet, path: "/containers/current/json", status: 200, body: jsonBody(t, item)}
	executor := fakeExecutor(t, list, inspect, volumeListing(t, volumeJSON(input, sourceClaim)), list, inspect)
	root, lock, err := executor.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stamp := resourceFence{Owner: resourceLabels(input), Resource: input.Resource}
	if err = writeFence(root, executor.fencePath(input.Resource.ID), stamp); err != nil {
		t.Fatal(err)
	}
	_ = root.Close()
	_ = lock.Close()
	applied := runtime.AppliedResource{Generation: 1, RevisionID: input.RevisionID, WorkDigest: work.Digest{1}, OperationID: work.ID{4}}
	executor.appliedReader = backupJournal{applied: applied}
	selectWriter := BackupSelection{Application: input.ApplicationID, Environment: input.Docker.EnvironmentID, Organization: input.Docker.OrganizationID, Claim: sourceClaim}
	source, err := executor.OpenBackup(t.Context(), selectWriter)
	if err != nil {
		t.Fatal(err)
	}
	if source.Origin().Revision != input.RevisionID || source.Origin().Image != input.ImageDigest {
		t.Fatal("incorrect owner")
	}
	if err = source.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = source.DumpVolume(t.Context(), io.Discard); !errors.Is(err, errcode.RUN002) {
		t.Fatal("wrote after releasing lock")
	}
	applied.Generation++
	executor.appliedReader = backupJournal{applied: applied}
	if _, err = executor.OpenBackup(t.Context(), selectWriter); !errors.Is(err, errcode.RES002) {
		t.Fatalf("stale writer accepted: %v", err)
	}
}

func TestBackupDatabaseRequiresWrapperAndExactCatalog(t *testing.T) {
	in := postgresPlacement(t)
	item := container.InspectResponse{Image: "image", Config: &container.Config{Labels: containerLabels(in), Entrypoint: []string{runtime.WorkloadEntrypoint, "docker-entrypoint", "-POSTGRES_PASSWORD", "--"}, Env: []string{"POSTGRES_PASSWORD_FILE=/run/secrets/POSTGRES_PASSWORD"}},
		Mounts: []container.MountPoint{{Type: mount.TypeVolume, Name: volumeName(sourceClaim), Destination: managedpg.MountPath, RW: true}}}
	image := map[string]any{"Id": "image", "RepoDigests": []string{imageReference(in)}, "Config": map[string]any{"Volumes": map[string]any{managedpg.MountPath: map[string]any{}}}}
	e := fakeExecutor(t, exchange{method: http.MethodGet, path: "/images/image/json", status: 200, body: jsonBody(t, image)})
	origin := work.BackupOrigin{Claim: sourceClaim, Image: in.ImageDigest, Database: "postgres"}
	if !e.matchesBackupProfile(t.Context(), item, origin) {
		t.Fatal("managed catalog rejected")
	}
	origin.Database = ""
	if e.matchesBackupProfile(t.Context(), item, origin) {
		t.Fatal("running database treated as a file backup")
	}
	origin.Database = "postgres"
	origin.Image[0] ^= 1
	if e.matchesBackupProfile(t.Context(), item, origin) {
		t.Fatal("unreviewed image accepted")
	}
	item.Config.Entrypoint = nil
	if databaseContainer(item, managedpg.MountPath) {
		t.Fatal("missing wrapper accepted")
	}
}

func TestPostgresBackupFramesExcludeStderrAndRejectTruncation(t *testing.T) {
	var data, out bytes.Buffer
	for i, value := range []string{"PGD", "private-error", "MP payload"} {
		data.Write([]byte{byte(1 + i%2), 0, 0, 0})
		data.Write(binary.BigEndian.AppendUint32(nil, uint32(len(value))))
		data.WriteString(value)
	}
	sink := &pgDumpWriter{dst: &out}
	if err := pgOutput(bufio.NewReader(bytes.NewReader(data.Bytes())), sink); err != nil || !sink.started || out.String() != "PGDMP payload" {
		t.Fatalf("invalid dump, err=%v", err)
	}
	data.Truncate(data.Len() - 1)
	if err := pgOutput(bufio.NewReader(&data), io.Discard); !errors.Is(err, ErrDatabaseBackup) {
		t.Fatal("truncation accepted")
	}
	if err := VerifyDatabase(&out); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDatabase(strings.NewReader("wrong")); err == nil {
		t.Fatal("invalid dump accepted")
	}
}

func TestRestoreDatabasePublishesAfterImportAndDropsOnlyItsOwnStage(t *testing.T) {
	for _, fail := range []string{"createdb", "pg_restore", "psql", "rename", ""} {
		t.Run("failure-"+fail, func(t *testing.T) {
			var commands []string
			var stage string
			run := func(_ context.Context, cmd []string, in io.Reader, _ io.Writer) error {
				tool := strings.TrimPrefix(cmd[0], "/usr/lib/postgresql/18/bin/")
				if tool == "psql" && strings.Contains(cmd[len(cmd)-1], "ALTER DATABASE") {
					tool = "rename"
				}
				commands = append(commands, tool)
				if !slices.Contains(cmd, "--no-password") || !slices.Contains(cmd, "--host=/var/run/postgresql") {
					t.Fatal("nonlocal or interactive connection")
				}
				if tool == "createdb" {
					stage = cmd[len(cmd)-1]
					if !strings.HasPrefix(stage, "cn_restore_") {
						t.Fatal("created a requested database directly")
					}
				}
				if tool == "pg_restore" {
					if !slices.Contains(cmd, "--single-transaction") || !slices.Contains(cmd, "--dbname="+stage) {
						t.Fatal("non-transactional or wrong target")
					}
					_, _ = io.Copy(io.Discard, in)
				}
				if tool == "dropdb" && cmd[len(cmd)-1] != stage {
					t.Fatal("wrong cleanup target")
				}
				if tool == "rename" && !strings.Contains(cmd[len(cmd)-1], "RENAME TO \"recovered\"") {
					t.Fatal("wrong publication")
				}
				if tool == fail {
					return os.ErrInvalid
				}
				return nil
			}
			target := DatabaseRestore{run: run, name: "recovered"}
			err := target.Restore(t.Context(), strings.NewReader("PGDMP sample"))
			switch fail {
			case "":
				if err != nil || !slices.Equal(commands, []string{"createdb", "pg_restore", "psql", "rename"}) {
					t.Fatal(commands, err)
				}
			case "createdb":
				if err == nil || len(commands) != 1 {
					t.Fatal("attempted cleanup of another database")
				}
			default:
				if err == nil || commands[len(commands)-1] != "dropdb" {
					t.Fatal("staging cleanup missing", commands)
				}
			}
		})
	}
}

func TestDatabaseRestorePreflightRejectsExistingName(t *testing.T) {
	calls := 0
	r := DatabaseRestore{name: "present", run: func(_ context.Context, cmd []string, _ io.Reader, out io.Writer) error {
		calls++
		if !strings.HasSuffix(cmd[0], "/psql") {
			t.Fatal("unexpected mutation")
		}
		_, err := io.WriteString(out, "1\n")
		return err
	}}
	if err := r.PreflightRestore(t.Context(), bytes.NewReader(nil)); !errors.Is(err, errcode.RES002) || calls != 1 {
		t.Fatalf("existing target was accepted: %v", err)
	}
}
