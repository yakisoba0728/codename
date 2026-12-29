package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/work"
)

func ownerDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestNodeBackupKeysRefuseReplacementAndKeepIdentityOffline(t *testing.T) {
	var output bytes.Buffer
	online, offline := ownerDir(t), ownerDir(t)
	recovery := filepath.Join(offline, "identity")
	args := []string{"backup", "init", "--key-dir", online, "--recovery-file", recovery}
	if code := Run(t.Context(), args, &output); code != 0 {
		t.Fatalf("init failed: %s", output.String())
	}
	original, err := os.ReadFile(recovery)
	if err != nil || len(original) == 0 || bytes.Contains(output.Bytes(), original) {
		t.Fatal("missing or exposed recovery identity")
	}
	if code := Run(t.Context(), args, &output); code == 0 {
		t.Fatal("duplicate key initialization accepted")
	}
	current, err := os.ReadFile(recovery)
	if err != nil || !bytes.Equal(current, original) {
		t.Fatal("existing recovery identity overwritten")
	}
	another := filepath.Join(offline, "other")
	if err := initBackupKeys(online, another); err == nil {
		t.Fatal("existing online keys overwritten")
	}
	if _, err := os.Stat(another); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("incomplete initialization left new recovery material")
	}
	if err := os.Chmod(recovery, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readBackupKeys(online, recovery, false); err == nil {
		t.Fatal("read a world-accessible identity")
	}
	keys, err := readBackupKeys(online, "", true)
	if err != nil {
		t.Fatal("capture needs recovery identity")
	}
	keys.destroy()
	if code := Run(t.Context(), []string{"backup", "create", "--password", "do-not-print"}, &output); code == 0 || strings.Contains(output.String(), "do-not-print") {
		t.Fatal("accepted or logged unsupported input")
	}
}

func TestNodeBackupCLIRequiresKindApprovalAndFreshName(t *testing.T) {
	base := []string{"create", "--state-dir", "/node", "--directory", "/storage", "--key-dir", "/keys", "--environment-id", work.ID{1}.String(), "--application-id", work.ID{2}.String(), "--claim-id", work.ID{3}.String()}
	parse := func(extra ...string) (backupCommand, error) {
		return parseBackupCommand(append(base, extra...), io.Discard)
	}
	c, err := parse("--kind", "postgresql", "--dry-run", "--if-due")
	if err != nil || c.selection.Database != "postgres" || !c.daily || !c.dryRun {
		t.Fatalf("valid flags rejected: %v", err)
	}
	for _, extra := range [][]string{
		{"--kind", "postgresql"},
		{"--kind", "postgresql", "--dry-run", "--confirm-plan", "x"},
		{"--kind", "postgresql", "--database", "--file", "--dry-run"},
		{"--kind", "volume", "--database", "postgres", "--dry-run"},
		{"--kind", "volume", "--new-claim-id", work.ID{5}.String(), "--dry-run"},
	} {
		if _, err := parse(extra...); err == nil {
			t.Fatal("ambiguous capture accepted")
		}
	}
	base[0] = "restore"
	base = append(base, "--id", work.Digest{1}.String(), "--recovery-file", "/private/key", "--dry-run")
	if _, err := parse("--kind", "volume", "--new-claim-id", work.ID{3}.String()); err == nil {
		t.Fatal("in-place volume restore")
	}
	if _, err := parse("--kind", "volume", "--new-claim-id", work.ID{4}.String()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"postgres", "template0", "p;select", "cn_restore_stage", ""} {
		if _, err := parse("--kind", "postgresql", "--new-database", name); err == nil {
			t.Fatalf("unexpected database name %q", name)
		}
	}
}

type ownerFixture struct {
	op     *localBackup
	out    *bytes.Buffer
	source backupstream.WorkloadDump
	writes int
}
type nodeDump func(context.Context, io.Writer) error

func (f nodeDump) Dump(ctx context.Context, out io.Writer) error { return f(ctx, out) }

func newOwnerFixture(t *testing.T) *ownerFixture {
	t.Helper()
	store, keyDir, recovery := ownerDir(t), ownerDir(t), filepath.Join(ownerDir(t), "recovery")
	if err := initBackupKeys(keyDir, recovery); err != nil {
		t.Fatal(err)
	}
	keys, err := readBackupKeys(keyDir, "", true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(keys.destroy)
	root, err := os.OpenRoot(store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	s := &backupstream.DirectoryObjects{Root: root}
	a, err := backupstream.NewArchive(s, store, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	f := &ownerFixture{out: new(bytes.Buffer)}
	f.source = backupstream.WorkloadDump{Origin: work.BackupOrigin{
		Installation: work.ID{1}, Organization: work.ID{2}, Target: work.ID{3}, Resource: work.ID{4}, Application: work.ID{5},
		Environment: work.ID{6}, Revision: work.ID{7}, Claim: work.ID{8}, Generation: 2, Fence: 4, Image: work.Digest{1}, Database: "postgres",
	}, Database: nodeDump(func(_ context.Context, w io.Writer) error {
		f.writes++
		_, err := io.WriteString(w, "PGDMP confidential fixture")
		return err
	})}
	state := nodeState{session: sessionConfig{InstallationID: work.ID{1}, OrganizationID: work.ID{2}, AgentID: work.ID{9}, EnrollmentGeneration: 2, TrustGeneration: 5}}
	f.op = &localBackup{archive: a, objects: s, keys: keys, state: state, cmd: backupCommand{action: "create", kind: "postgresql", daily: true, store: store, keyDir: keyDir, recovery: recovery, limit: 2 << 20, output: f.out}}
	return f
}

func (f *ownerFixture) capture(t *testing.T, now time.Time) backupResult {
	t.Helper()
	f.out.Reset()
	f.op.cmd.confirm = f.op.plan(f.source.Origin, nil).digest()
	if err := f.op.create(t.Context(), f.source, func() error { return nil }, now); err != nil {
		t.Fatal(err)
	}
	var result backupResult
	if err := json.Unmarshal(f.out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestNodeBackupDailyReviewAndCiphertextVerification(t *testing.T) {
	f := newOwnerFixture(t)
	b := f.op
	now := time.Date(2026, 12, 25, 23, 59, 0, 0, time.UTC)
	b.cmd.dryRun = true
	if err := b.create(t.Context(), f.source, func() error { return nil }, now); err != nil || f.writes != 0 {
		t.Fatal("dry run produced an archive")
	}
	var plan struct {
		Confirm string `json:"confirmPlan"`
	}
	if json.Unmarshal(f.out.Bytes(), &plan) != nil || len(plan.Confirm) != 64 {
		t.Fatal("missing digest")
	}
	b.cmd.dryRun, b.cmd.confirm = false, plan.Confirm
	stale := f.source
	stale.Origin.Generation++
	if err := b.create(t.Context(), stale, func() error { return nil }, now); !errors.Is(err, errLocalConfirmation) || f.writes != 0 {
		t.Fatal("stale approval ignored")
	}
	first := f.capture(t, now)
	if first.Status != "created" || f.writes != 1 {
		t.Fatal("capture missing")
	}
	again := f.capture(t, now.Add(time.Second))
	if again.Status != "already-captured" || again.ID != first.ID || f.writes != 1 {
		t.Fatal("repeated daily capture")
	}
	data, err := os.ReadFile(filepath.Join(b.cmd.store, first.ID, "0"))
	if err != nil || bytes.Contains(data, []byte("confidential")) {
		t.Fatal("plaintext object")
	}
	data[0] ^= 1
	if err = os.WriteFile(filepath.Join(b.cmd.store, first.ID, "0"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = b.create(t.Context(), f.source, func() error { return nil }, now); !errors.Is(err, errLocalIntegrity) || f.writes != 1 {
		t.Fatal("corrupt daily archive suppressed a failure")
	}
	next := f.capture(t, now.Add(time.Minute))
	if next.ID == first.ID || next.Status != "created" || f.writes != 2 {
		t.Fatal("UTC day did not advance")
	}
}

type freshRestoreRecorder struct{ inspections, writes int }

func (r *freshRestoreRecorder) PreflightRestore(_ context.Context, src io.Reader) error {
	r.inspections++
	_, err := io.Copy(io.Discard, src)
	return err
}
func (r *freshRestoreRecorder) Restore(_ context.Context, src io.Reader) error {
	r.writes++
	_, err := io.Copy(io.Discard, src)
	return err
}

func TestNodeBackupRestoreAuthenticatesBeforeWritingAndBindsNewName(t *testing.T) {
	f := newOwnerFixture(t)
	result := f.capture(t, time.Now().UTC())
	b := f.op
	keys, err := readBackupKeys(b.cmd.keyDir, b.cmd.recovery, false)
	if err != nil {
		t.Fatal(err)
	}
	defer keys.destroy()
	b.keys = keys
	b.cmd.id, _ = backupstream.ParseDigest(result.ID)
	if err = b.verify(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = b.list(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.state.session.OrganizationID = work.ID{33}
	if err = b.verify(t.Context()); !errors.Is(err, errLocalIntegrity) {
		t.Fatal("cross-organization recovery accepted")
	}
	b.state.session.OrganizationID = work.ID{2}
	m, err := b.load(t.Context(), b.cmd.id)
	if err != nil {
		t.Fatal(err)
	}
	target := &freshRestoreRecorder{}
	b.cmd.action, b.cmd.newDatabase, b.cmd.dryRun, b.cmd.daily = "restore", "recovered", true, false
	active := f.source.Origin
	if err = b.restoreReviewed(t.Context(), m, active, target); err != nil || target.writes != 0 || target.inspections != 1 {
		t.Fatalf("preflight: %v", err)
	}
	b.cmd.dryRun, b.cmd.confirm = false, b.plan(active, &m).digest()
	b.cmd.newDatabase = "mutated"
	if err = b.restoreReviewed(t.Context(), m, active, target); !errors.Is(err, errLocalConfirmation) || target.writes != 0 {
		t.Fatal("unreviewed name")
	}
	b.cmd.newDatabase = "recovered"
	if err = b.restoreReviewed(t.Context(), m, active, target); err != nil || target.writes != 1 || target.inspections != 2 {
		t.Fatal("restore failed", err)
	}
	if err = os.Remove(filepath.Join(b.cmd.store, result.ID, "0")); err != nil {
		t.Fatal(err)
	}
	if err = b.restoreReviewed(t.Context(), m, active, target); err == nil || target.writes != 1 || target.inspections != 2 {
		t.Fatal("missing data reached target")
	}
}

func TestNodeBackupPreparesAnOlderArchiveForOfflineTransfer(t *testing.T) {
	f := newOwnerFixture(t)
	captured := f.capture(t, time.Now().UTC())
	b := f.op
	id, ok := backupstream.ParseDigest(captured.ID)
	if !ok {
		t.Fatal("missing id")
	}
	if _, err := b.archive.VerifyTransfer(t.Context(), id, b.trust()); err != nil {
		t.Fatal("new capture was not signed for transfer")
	}
	if err := os.Remove(filepath.Join(b.cmd.store, captured.ID, "transfer")); err != nil {
		t.Fatal(err)
	}
	keys, err := readBackupKeys(b.cmd.keyDir, b.cmd.recovery, false)
	if err != nil {
		t.Fatal(err)
	}
	defer keys.destroy()
	b.keys = keys
	b.cmd.id = id
	f.out.Reset()
	if err := b.prepareUpload(t.Context()); err != nil || !strings.Contains(f.out.String(), "ready-for-upload") {
		t.Fatal("could not authorize older capture")
	}
	if _, err := b.archive.VerifyTransfer(t.Context(), id, b.trust()); err != nil {
		t.Fatal(err)
	}
	b.state.session.OrganizationID = work.ID{33}
	if err := b.prepareUpload(t.Context()); err == nil {
		t.Fatal("cross-organization upload authorized")
	}
}
