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

type databaseRestoreScript struct {
	t           *testing.T
	fail, stage string
	commands    []string
}

func (s *databaseRestoreScript) run(_ context.Context, cmd []string, in io.Reader, _ io.Writer) error {
	tool := strings.TrimPrefix(cmd[0], "/usr/lib/postgresql/18/bin/")
	last := cmd[len(cmd)-1]
	if tool == "psql" && strings.Contains(last, "ALTER DATABASE") {
		tool = "rename"
	}
	s.commands = append(s.commands, tool)
	if !slices.Contains(cmd, "--no-password") || !slices.Contains(cmd, "--host=/var/run/postgresql") {
		s.t.Fatal("nonlocal or interactive connection")
	}
	switch tool {
	case "createdb":
		s.stage = last
		if !strings.HasPrefix(last, "cn_restore_") {
			s.t.Fatal("created a requested database directly")
		}
	case "pg_restore":
		if !slices.Contains(cmd, "--single-transaction") || !slices.Contains(cmd, "--dbname="+s.stage) {
			s.t.Fatal("non-transactional or wrong target")
		}
		_, _ = io.Copy(io.Discard, in)
	case "dropdb":
		if last != s.stage {
			s.t.Fatal("wrong cleanup target")
		}
	case "rename":
		if !strings.Contains(last, "RENAME TO \"recovered\"") {
			s.t.Fatal("wrong publication")
		}
	}
	if tool == s.fail {
		return os.ErrInvalid
	}
	return nil
}

func TestRestoreDatabasePublishesAfterImportAndDropsOnlyItsOwnStage(t *testing.T) {
	for _, tc := range []struct {
		fail     string
		commands []string
	}{
		{"createdb", []string{"createdb"}},
		{"pg_restore", []string{"createdb", "pg_restore", "dropdb"}},
		{"psql", []string{"createdb", "pg_restore", "psql", "dropdb"}},
		{"rename", []string{"createdb", "pg_restore", "psql", "rename", "dropdb"}},
		{"", []string{"createdb", "pg_restore", "psql", "rename"}},
	} {
		t.Run("failure-"+tc.fail, func(t *testing.T) {
			script := &databaseRestoreScript{t: t, fail: tc.fail}
			target := DatabaseRestore{run: script.run, name: "recovered"}
			err := target.Restore(t.Context(), strings.NewReader("PGDMP sample"))
			if (err == nil) != (tc.fail == "") || !slices.Equal(script.commands, tc.commands) {
				t.Fatal(script.commands, err)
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

func TestMirroredDatabaseBackupRequiresExactDeployedRepository(t *testing.T) {
	in := postgresPlacement(t)
	in.Docker.Repository = "registry.example.test/team/postgres"
	item := container.InspectResponse{Image: "image", Config: &container.Config{Labels: containerLabels(in),
		Entrypoint: []string{runtime.WorkloadEntrypoint, "docker-entrypoint", "-POSTGRES_PASSWORD", "--"},
		Env:        []string{"POSTGRES_PASSWORD_FILE=/run/secrets/POSTGRES_PASSWORD"}},
		Mounts: []container.MountPoint{{Type: mount.TypeVolume, Name: volumeName(sourceClaim), Destination: managedpg.MountPath, RW: true}}}
	if !runtime.ManagedPostgreSQL(in) || item.Config.Labels[dbMirrorLabel] != in.Docker.Repository {
		t.Fatal("approved mirror not bound")
	}
	image := map[string]any{"Id": "image", "RepoDigests": []string{imageReference(in)}, "Config": map[string]any{"Volumes": map[string]any{managedpg.MountPath: map[string]any{}}}}
	read := exchange{method: http.MethodGet, path: "/images/image/json", status: 200, body: jsonBody(t, image)}
	e := fakeExecutor(t, read, read)
	origin := work.BackupOrigin{Claim: sourceClaim, Image: in.ImageDigest, Database: "postgres"}
	if !e.matchesBackupProfile(t.Context(), item, origin) {
		t.Fatal("verified mirror rejected")
	}
	item.Config.Labels[dbMirrorLabel] = "registry.example.test/team/other"
	if e.matchesBackupProfile(t.Context(), item, origin) {
		t.Fatal("accepted a different repository")
	}
}
