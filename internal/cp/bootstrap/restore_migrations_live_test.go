//go:build linux && integration

package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/backup"
	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/recovery"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit"
)

func testBackupMigrationCompatibility(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	source, err := url.Parse(dsn)
	requireKeyTest(t, err)
	checkpointFixtureSQL(t, ctx, source, testkit.PostgresInstallSQL(t, "../../../db", source.Path[1:]))
	migrateCheckpointFixture(t, ctx, source, "up-to", "145")
	installation, org := work.ID{1}, work.ID{2}
	checkpointFixtureSQL(t, ctx, source, `
		INSERT INTO codename.installations(id,access_profile,isolation_profile,management_origin)
		VALUES (:'install','local','standard','https://fixture.example');
		INSERT INTO codename.organizations(id,installation_id,name) VALUES(:'org',:'install','fixture');
	`, "install="+installation.String(), "org="+org.String())
	reader := checkpointFixtureLogin(t, ctx, source, "backup")
	checkpointFixtureSQL(t, ctx, source, "GRANT CONNECT ON DATABASE codename_test TO rehearsal_backup;")
	dumpDSN, dumpPass := checkpointFixtureConnection(t, reader)
	dump := checkpointBackupTool(t, dumpDSN, dumpPass).WithSnapshotEvidence(postgres.CaptureBackupEvidence)
	dir := t.TempDir()
	requireKeyTest(t, os.Chmod(dir, 0700))
	archive, err := backup.NewArchive(checkpointArchiveObjects{}, dir, 16<<20)
	requireKeyTest(t, err)
	recipient, identity, err := backup.GenerateRecoveryKey()
	requireKeyTest(t, err)
	t.Cleanup(identity.Destroy)
	public, sign := checkpointSigningFixture(t)
	create := func() backup.Manifest {
		t.Helper()
		m, err := archive.CreateForOrganization(ctx, dump, installation, org, time.Now(), recipient, sign)
		requireKeyTest(t, err)
		return m
	}
	old := create()
	migrateCheckpointFixture(t, ctx, source, "up-to", "157")
	beforeOrdinals := create()
	migrateCheckpointFixture(t, ctx, source, "up-to", "158")
	beforeScale := create()
	migrateCheckpointFixture(t, ctx, source, "up")
	current := create()
	checkpointFixtureSQL(t, ctx, source, "INSERT INTO codename_migrations.goose_db_version(version_id,is_applied) VALUES (9999,true);")
	newer := create()

	writer := checkpointFixtureLogin(t, ctx, source, "migrator")
	checkpointFixtureSQL(t, ctx, source, "CREATE DATABASE restore_target TEMPLATE template0;")
	target := *source
	target.Path = "/restore_target"
	writer.Path = target.Path
	checkpointFixtureSQL(t, ctx, &target, testkit.PostgresRoleSQL(t, "../../../db", "restore_target", false))
	checkpointFixtureSQL(t, ctx, &target, "GRANT CONNECT ON DATABASE restore_target TO rehearsal_migrator;")
	writerDSN, pass := checkpointFixtureConnection(t, writer)
	start := restoreStart{scratch: dir, passfile: pass, tool: "/usr/lib/postgresql/18/bin/pg_restore", dbaPrepared: true}
	files := recoveryDatabaseFiles{admin: target.String(), logins: checkpointRestoreLogins(map[string]string{
		"backup": "rehearsal_backup", "migrator": "rehearsal_migrator",
	})}
	for _, login := range files.logins {
		if login.Base == string(postgres.Recovery) {
			address := target
			address.User = url.UserPassword(login.Login, login.Password)
			files.recoveryDSN = address.String()
		}
	}
	var started bool
	restore := func(m backup.Manifest) error {
		return identity.Reveal(func(raw []byte) error {
			input := restoreArchiveInputs{artifact: m.Digest, public: public, dsn: writerDSN, kit: restoreKit{BackupIdentity: string(raw)}}
			return start.importArchive(ctx, installation, input, files, &started, archive, org)
		})
	}
	verify := archiveVerification{
		archive: archive, public: public, recovery: identity, restore: archiveRestoreTarget{checkpointBackupTool(t, writerDSN, pass)},
		rehearse: func(ctx context.Context, apply, check func(context.Context) error) error {
			return postgres.OnEmptyBackupTarget(ctx, writerDSN, pass, "", apply, check)
		},
		checkpoint: func(context.Context, work.ID, ports.BackupDatabaseEvidence) (postgres.CheckpointKeyRef, error) {
			t.Fatal("incompatible archive reached checkpoint verification")
			return postgres.CheckpointKeyRef{}, nil
		},
	}
	for _, tc := range []struct {
		version  string
		manifest backup.Manifest
	}{{"0145", old}, {"0157", beforeOrdinals}, {"0158", beforeScale}, {"9999", newer}} {
		m := tc.manifest
		_, err := verify.execute(ctx, ports.BackupArchiveRequest{Installation: installation, Organization: org,
			Artifact: m.Digest, Manifest: m.EncryptedDigest})
		assertMigrationAdvice(t, err, tc.version)
		assertMigrationAdvice(t, restore(m), tc.version)
		if started || checkpointFixtureSQL(t, ctx, &target, "SELECT to_regnamespace('codename') IS NULL;") != "t" {
			t.Fatal("incompatible archive populated the target or rotated logins")
		}
	}
	requireKeyTest(t, restore(current))
	status, err := rotatedRecoveryStatus(ctx, installation, files)
	requireKeyTest(t, err)
	if !started || status.Stage != recovery.AwaitingCheckpoint {
		t.Fatalf("matching restore did not initialize recovery: %+v", status)
	}
	checkpointFixtureSQL(t, ctx, &target, `
		UPDATE codename.recovery_states SET stage='awaiting-providers';
		INSERT INTO codename.recovery_targets (installation_id,target_kind,org_id,target_id)
		SELECT installation_id,'provider',id,id FROM codename.organizations;
	`)
	// A resumed command must also stop before the provider query if an
	// earlier release left an incompatible recovery in progress.
	checkpointFixtureSQL(t, ctx, &target, "ALTER TABLE codename.provider_account_revocations RENAME TO missing_revocations;")
	_, err = rotatedRecoveryStatus(ctx, installation, files)
	assertMigrationAdvice(t, err, "0151")
	checkpointFixtureSQL(t, ctx, &target, "ALTER TABLE codename.missing_revocations RENAME TO provider_account_revocations;")
	status, err = rotatedRecoveryStatus(ctx, installation, files)
	requireKeyTest(t, err)
	if len(status.Targets) != 1 || status.Targets[0].State != recovery.TargetPending {
		t.Fatalf("provider status after restore: %+v", status)
	}
}

func assertMigrationAdvice(t *testing.T, err error, version string) {
	t.Helper()
	var out bytes.Buffer
	if !errors.Is(err, errcode.REQ006) || reportRestoreError(&out, err) != 1 ||
		!strings.Contains(out.String(), version) || !strings.Contains(out.String(), "codename-server") {
		t.Fatalf("incompatible restore returned %v, advice=%q, want migration %s", err, out.String(), version)
	}
}
