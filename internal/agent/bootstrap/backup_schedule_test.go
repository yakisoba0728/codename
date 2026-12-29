package bootstrap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	dockerexec "github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/work"
)

type scheduleFixture struct {
	t                                    *testing.T
	owner                                *ownerFixture
	job, node, credential                string
	now                                  time.Time
	remote                               backupstream.WorkloadDestination
	uploads                              []string
	outage, wrongAck, captureError, held bool
	interrupt                            []byte
}

type scheduledVolume struct{ f *ownerFixture }

func (d scheduledVolume) DumpVolume(_ context.Context, dst io.Writer) (work.VolumeEvidence, error) {
	d.f.writes++
	_, err := io.WriteString(dst, "confidential stopped writer data")
	return work.VolumeEvidence{Claim: d.f.source.Origin.Claim, Content: work.Digest{7}, Entries: 1}, err
}

func newScheduleFixture(t *testing.T, kind string) *scheduleFixture {
	t.Helper()
	f := newOwnerFixture(t)
	if kind == "volume" {
		f.source.Origin.Database = ""
		f.source.Volume, f.source.Database = scheduledVolume{f}, nil
	}
	f.op.cmd.kind = kind
	src := f.source.Origin
	return &scheduleFixture{t: t, owner: f, job: ownerDir(t), node: ownerDir(t), credential: filepath.Join(ownerDir(t), "private-source.json"),
		now: time.Date(2026, 12, 25, 2, 30, 0, 0, time.UTC),
		remote: backupstream.WorkloadDestination{Installation: src.Installation, Organization: src.Organization, Endpoint: "https://s3.example.test",
			Bucket: "app-backup", Prefix: "team/archive", Region: "us-east-1", KeySHA256: work.Digest(sha256.Sum256(f.op.keys.public)).String()},
	}
}

func (f *scheduleFixture) args(remote bool) []string {
	c, src := f.owner.op.cmd, f.owner.source.Origin
	args := []string{"schedule", "--job-dir", f.job, "--at", "02:30", "--state-dir", f.node, "--directory", c.store, "--key-dir", c.keyDir,
		"--kind", c.kind, "--environment-id", src.Environment.String(), "--application-id", src.Application.String(), "--claim-id", src.Claim.String(), "--max-bytes", "2097152"}
	if remote {
		return append(args, "--credential-file", f.credential)
	}
	return append(args, "--local-only")
}

func (f *scheduleFixture) capture(ctx context.Context, c backupCommand) error {
	op := *f.owner.op
	op.cmd = c
	src := f.owner.source
	if c.selection.Claim != src.Origin.Claim || c.selection.Database != src.Origin.Database || c.recovery != "" || !c.daily {
		f.t.Fatal("scheduled capture changed the approved source or requested a recovery key")
	}
	if f.captureError {
		src.Database = nodeDump(func(context.Context, io.Writer) error { return errors.New("fixture-secret") })
	}
	if !c.dryRun {
		start := op.cmd.beforeDaily
		op.cmd.beforeDaily = func(at time.Time) error {
			if err := start(at); err != nil {
				return err
			}
			raw, err := os.ReadFile(filepath.Join(f.job, scheduleFile))
			f.interrupt = raw
			return err
		}
	}
	return op.create(ctx, src, func() error {
		if f.held {
			return dockerexec.ErrWritersHeld
		}
		return nil
	}, f.now)
}

func (f *scheduleFixture) transfer(ctx context.Context, p schedulePlan, id string) ([]byte, error) {
	args, err := workloadArchiveArgs(p, id)
	if err != nil || args[0] != "workload-archive" || p.Credential != f.credential ||
		!slices.Contains(args, filepath.Join(f.owner.op.cmd.keyDir, backupSignerFile)) ||
		strings.Contains(strings.Join(args, " "), backupSeedFile) || slices.Contains(args, f.owner.op.cmd.recovery) {
		f.t.Fatal("private file or wrong storage arguments")
	}
	if id == "" {
		if args[1] != "inspect" {
			f.t.Fatal("planning contacted object storage")
		}
		return json.Marshal(map[string]any{"destination": f.remote, "destinationDigest": f.remote.Digest()})
	}
	if args[1] != "upload" || !slices.Contains(args, id) || !slices.Contains(args, p.Destination.Digest()) {
		f.t.Fatal("transfer did not pin archive and destination")
	}
	f.uploads = append(f.uploads, id)
	if f.outage || p.Destination.Digest() != f.remote.Digest() {
		return []byte("fixture-secret"), errors.New("fixture-secret")
	}
	artifact, ok := backupstream.ParseDigest(id)
	if !ok {
		f.t.Fatal("bad artifact")
	}
	size, err := f.owner.op.archive.VerifyTransfer(ctx, artifact, f.owner.op.trust())
	if err != nil {
		return nil, err
	}
	if f.wrongAck {
		size++
	}
	return json.Marshal(map[string]any{"id": id, "bytes": size, "destinationDigest": f.remote.Digest(), "action": "upload", "status": "ciphertext-verified"})
}

type scheduleAnswer struct {
	ID         string            `json:"jobId"`
	Plan       schedulePlan      `json:"schedule"`
	Confirm    string            `json:"confirmPlan"`
	Phase      string            `json:"phase"`
	Result     string            `json:"result"`
	Pending    int               `json:"pendingCount"`
	Queue      []scheduleArchive `json:"pending"`
	Captured   *scheduleArchive  `json:"lastCapture"`
	Success    *scheduleSuccess  `json:"lastSuccess"`
	Incomplete string            `json:"incompleteId"`
	Skipped    string            `json:"skippedDay"`
}

func (f *scheduleFixture) call(success bool, args ...string) scheduleAnswer {
	f.t.Helper()
	var out bytes.Buffer
	runtime := scheduleRuntime{now: func() time.Time { return f.now }, capture: f.capture, transfer: f.transfer}
	exit := runBackupSchedule(f.t.Context(), args, &out, runtime)
	if strings.Contains(out.String(), "fixture-secret") || strings.Contains(out.String(), "confidential") ||
		(args[0] != "schedule" && (strings.Contains(out.String(), f.credential) || strings.Contains(out.String(), f.owner.op.cmd.keyDir))) {
		f.t.Fatal("private data escaped")
	}
	if (exit == 0) != success {
		f.t.Fatalf("unexpected %s exit=%d: %s", args[0], exit, out.String())
	}
	var answer scheduleAnswer
	if success || json.Valid(out.Bytes()) {
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			f.t.Fatal(err)
		}
	}
	return answer
}

func (f *scheduleFixture) approve(remote bool) scheduleAnswer {
	f.t.Helper()
	args := f.args(remote)
	dry := f.call(true, append(args, "--dry-run")...)
	if dry.Confirm != dry.Plan.digest() || dry.Plan.Capture.Applied != bindBackup(f.owner.source.Origin) ||
		dry.Plan.Capture.PauseWriter != (f.owner.op.cmd.kind == "volume") || f.owner.writes != 0 || len(f.uploads) != 0 {
		f.t.Fatal("dry run wrote data or failed to identify the actual writer")
	}
	approved := f.call(true, append(args, "--confirm-plan", dry.Confirm)...)
	if approved.Phase != "configured" || approved.ID != dry.Confirm {
		f.t.Fatal("wrong approved job")
	}
	info, err := os.Stat(filepath.Join(f.job, scheduleFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		f.t.Fatal("job file is not private")
	}
	return dry
}

func (f *scheduleFixture) run(success bool, args ...string) scheduleAnswer {
	f.t.Helper()
	return f.call(success, append([]string{"run", "--job-dir", f.job}, args...)...)
}

func TestDailyScheduleCapturesOnlyWhenDueAndChecksSuccess(t *testing.T) {
	for _, kind := range []string{"volume", "postgresql"} {
		t.Run(kind, func(t *testing.T) {
			f := newScheduleFixture(t, kind)
			f.now = f.now.Add(-time.Minute)
			approved := f.approve(false)
			f.call(false, append(f.args(false), "--confirm-plan", approved.Confirm)...)
			if f.run(true).Result != "not-due" || f.owner.writes != 0 {
				t.Fatal("capture ran before approved UTC time")
			}
			f.now = f.now.Add(time.Minute)
			result := f.run(true)
			if result.Success == nil || result.Success.ID != result.Captured.ID || result.Pending != 0 || f.owner.writes != 1 || len(f.uploads) != 0 {
				t.Fatal("local verified capture was not recorded")
			}
			if f.run(true).Result != "not-due" || f.owner.writes != 1 {
				t.Fatal("duplicate capture")
			}
			f.now = f.now.Add(24 * time.Hour)
			changed := f.run(true)
			if changed.Success == nil || changed.Success.ID == result.Success.ID || f.owner.writes != 2 {
				t.Fatal("missed next UTC day")
			}
			f.checkPublicStatus(approved.Confirm, changed.Success.ID)
		})
	}
}

func (f *scheduleFixture) checkPublicStatus(approved, archive string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.owner.op.cmd.keyDir, backupSeedFile)); err != nil {
		f.t.Fatal(err)
	}
	status := f.call(true, "status", "--job-dir", f.job)
	if status.Success == nil || status.Success.ID != archive || status.ID != approved || status.Phase != "succeeded" {
		f.t.Fatal("read-only status needs the private seed or lost last success")
	}
	f.run(false)
}

func TestScheduleRetriesTheSameIDAndDrainsBacklogAfterRollover(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	f.outage = true
	first := f.run(false)
	if first.Pending != 1 || first.Success != nil || first.Phase != "upload-failed" || first.Captured == nil {
		t.Fatal("false success after failed upload")
	}
	if f.run(false).Pending != 1 || f.owner.writes != 1 || !slices.Equal(f.uploads, []string{first.Captured.ID, first.Captured.ID}) {
		t.Fatal("retry did not reuse ciphertext")
	}
	f.now = f.now.Add(24 * time.Hour)
	f.outage = false
	f.wrongAck = true
	second := f.run(false)
	if second.Pending != 2 || second.Success != nil || f.owner.writes != 2 {
		t.Fatal("wrong upload receipt or previous failure suppressed next capture")
	}
	f.wrongAck = false
	f.now = f.now.Add(time.Minute)
	done := f.run(true)
	if done.Success == nil || done.Pending != 0 || done.Success.ID != second.Captured.ID || f.owner.writes != 2 || done.Phase != "succeeded" {
		t.Fatal("backlog, success or acknowledgment mismatch")
	}
	if !slices.Equal(f.uploads[4:], []string{second.Captured.ID, first.Captured.ID}) {
		t.Fatal("did not drain both captures")
	}
	if f.run(true).Result != "not-due" || len(f.uploads) != 6 {
		t.Fatal("duplicate upload")
	}
}

func TestScheduleRejectsConcurrentRunsAndPlanChanges(t *testing.T) {
	f := newScheduleFixture(t, "volume")
	review := f.call(true, append(f.args(true), "--dry-run")...)
	f.remote.Bucket = "changed"
	f.call(false, append(f.args(true), "--confirm-plan", review.Confirm)...)
	f.remote.Bucket = "app-backup"
	f.approve(true)
	dir, err := update.OpenStateDirectory(f.job)
	if err != nil {
		t.Fatal(err)
	}
	if err = update.TryExclusiveLock(dir); err != nil {
		t.Fatal(err)
	}
	f.run(false)
	f.call(true, "status", "--job-dir", f.job)
	if err = dir.Close(); err != nil {
		t.Fatal(err)
	}
	old := f.owner.op.state.session
	f.owner.op.state.session.TrustGeneration++
	if f.run(false).Phase != "review-required" {
		t.Fatal("trust change ignored")
	}
	f.owner.op.state.session = old
	f.owner.op.state.session.EnrollmentGeneration++
	f.run(false)
	f.owner.op.state.session = old
	f.owner.op.state.session.AgentID = work.ID{44}
	f.run(false)
	f.owner.op.state.session = old
	f.owner.source.Origin.Generation++
	f.run(false)
	f.owner.source.Origin.Generation--
	f.owner.source.Origin.Fence++
	f.run(false)
	if f.owner.writes != 0 || len(f.uploads) != 0 {
		t.Fatal("unapproved capture or transfer")
	}
}

func TestScheduleListsSignedPendingCapturesAfterWriterChanges(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	f.outage = true
	first := f.run(false)
	f.now = f.now.Add(24 * time.Hour)
	second := f.run(false)
	f.owner.op.state.session.TrustGeneration++
	stale := f.run(false)
	if stale.Phase != "review-required" || stale.Pending != 2 || stale.Queue != nil || second.Queue != nil {
		t.Fatal("a stale writer lost its queue or printed the entire backlog to the journal")
	}
	if err := os.Remove(filepath.Join(f.owner.op.cmd.keyDir, backupSeedFile)); err != nil {
		t.Fatal(err)
	}
	list := f.call(true, "status", "--job-dir", f.job, "--pending")
	if len(list.Queue) != 2 || list.Queue[0].ID != first.Captured.ID || list.Queue[1].ID != second.Captured.ID {
		t.Fatal("operator cannot identify every pending archive on the retired job")
	}
	f.run(false, "--pending")
	if f.owner.writes != 2 || len(f.uploads) != 3 {
		t.Fatal("listing the backlog caused a capture or transfer")
	}
}

func TestScheduleRecoversAnAcknowledgedLocalReceiptAfterInterruptedPublication(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	f.outage = true
	partial := f.run(false)
	if err := update.WriteFile(filepath.Join(f.job, scheduleFile), f.interrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after the signed daily receipt but before the job's
	// pending list was fsynced. Restart after UTC midnight, before today's slot.
	f.now = f.now.Add(22 * time.Hour)
	f.outage = false
	delivered := f.run(true)
	if delivered.Success == nil || delivered.Success.ID != partial.Captured.ID || delivered.Pending != 0 || f.owner.writes != 1 {
		t.Fatal("lost the committed archive or performed another capture")
	}
}

func TestScheduleNeverConsumesAChangedOrMissingDailyReceipt(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	f.outage = true
	first := f.run(false)
	if err := update.WriteFile(filepath.Join(f.job, scheduleFile), f.interrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.owner.op.cmd.store, first.Captured.ID, "0"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.outage = false
	answer := f.run(false, "--skip-incomplete", scheduleDay(f.now))
	if answer.Phase != "attention" || answer.Success != nil || f.owner.writes != 1 || len(f.uploads) != 1 {
		t.Fatal("invalid ciphertext accepted or retried with fresh data")
	}
}

func TestScheduleHoldsUncertainCaptureUntilReviewAndSkipsOnlyThatDay(t *testing.T) {
	f := newScheduleFixture(t, "volume")
	f.approve(true)
	f.held = true
	first := f.run(false)
	if first.Phase != "attention" || first.Success != nil || first.Incomplete == "" || f.owner.writes != 1 {
		t.Fatal("writer problem was not reported")
	}
	f.held = false
	f.run(false)
	f.run(false, "--skip-incomplete", "2026-12-24")
	resolved := f.run(true, "--skip-incomplete", scheduleDay(f.now))
	if resolved.Skipped != "2026-12-25" || resolved.Success != nil || f.owner.writes != 1 || len(f.uploads) != 0 {
		t.Fatal("incomplete capture counted as success or repeated")
	}
	if _, err := os.Stat(filepath.Join(f.owner.op.cmd.store, first.Incomplete, "manifest")); err != nil {
		t.Fatal("operator's ciphertext was removed")
	}
	f.now = f.now.Add(24 * time.Hour)
	if f.run(true).Phase != "succeeded" || f.owner.writes != 2 || len(f.uploads) != 1 {
		t.Fatal("resumption did not capture on the next day")
	}
}

func TestScheduleRetriesFailedDumpAndKeepsLastSuccess(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	first := f.run(true)
	f.now = f.now.Add(24 * time.Hour)
	f.captureError = true
	failed := f.run(false)
	if failed.Phase != "capture-failed" || failed.Success == nil || failed.Success.ID != first.Success.ID || len(f.uploads) != 1 {
		t.Fatal("failed dump altered success or uploaded partial data")
	}
	f.captureError = false
	resumed := f.run(true)
	if resumed.Phase != "succeeded" || resumed.Success.ID == first.Success.ID || len(f.uploads) != 2 {
		t.Fatal("failed dump was not retried")
	}
	f.now = f.now.Add(-24 * time.Hour)
	f.run(false)
}

func TestScheduleCannotBeCopiedRetargetedOrRewritten(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	path := filepath.Join(f.job, scheduleFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(f.credential, []byte("fixture-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("fixture-secret")) || bytes.Contains(raw, []byte(f.owner.op.cmd.recovery)) {
		t.Fatal("credential persisted in job")
	}
	other := ownerDir(t)
	if err := os.WriteFile(filepath.Join(other, scheduleFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.call(false, "run", "--job-dir", other)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	f.run(false)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][]byte{
		bytes.Replace(raw, []byte("02:30"), []byte("03:30"), 1),
		bytes.Replace(raw, []byte("configured"), []byte("succeeded"), 1),
		bytes.Replace(raw, []byte(`"phase":`), []byte(`"phase":"succeeded","phase":`), 1),
		bytes.Replace(raw, []byte("app-backup"), []byte("other-bucket"), 1),
	} {
		if bytes.Equal(raw, change) {
			t.Fatal("test did not change the state")
		}
		if err := os.WriteFile(path, change, 0o600); err != nil {
			t.Fatal(err)
		}
		f.call(false, "status", "--job-dir", f.job)
		f.run(false)
	}
	if f.owner.writes != 0 || len(f.uploads) != 0 {
		t.Fatal("untrusted state invoked capture or storage")
	}
}

func TestScheduleRejectsUnsafeInputsAndWrongStorageScope(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	for _, extra := range [][]string{
		{"--at", "24:00"}, {"--at", "2:30"}, {"--job-dir", f.owner.op.cmd.store}, {"--credential-file", filepath.Join(f.owner.op.cmd.keyDir, "s3.json")},
		{"--local-only"}, {"--if-due=false"}, {"--recovery-file", "offline"}, {"--server", "/tmp/other"}, {"--secret-key", "fixture-secret"},
		{"--job-dir", "relative"}, {"--directory", f.node}, {"--state-dir", filepath.Join(f.job, "node")}, {"--credential-file", ""},
	} {
		f.call(false, append(append(f.args(true), "--dry-run"), extra...)...)
	}
	baseline := f.remote
	for _, edit := range []func(*backupstream.WorkloadDestination){
		func(d *backupstream.WorkloadDestination) { d.Installation = work.ID{98} },
		func(d *backupstream.WorkloadDestination) { d.Organization = work.ID{99} },
		func(d *backupstream.WorkloadDestination) { d.KeySHA256 = strings.Repeat("a", 64) },
	} {
		f.remote = baseline
		edit(&f.remote)
		f.call(false, append(f.args(true), "--dry-run")...)
	}
	if f.owner.writes != 0 || len(f.uploads) != 0 {
		t.Fatal("invalid command executed")
	}
}

func TestWorkloadBackupUnitsUseOnlyApprovedJobDirectory(t *testing.T) {
	unit := func(kind string) string {
		raw, err := os.ReadFile("../../../deploy/systemd/codename-workload-backup@." + kind)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	service, timer := unit("service"), unit("timer")
	for _, required := range []string{"User=codename-node", "Group=codename-node", "UMask=0077", "ProtectSystem=strict", "NoNewPrivileges=yes", "Type=oneshot"} {
		if !strings.Contains(service, required+"\n") {
			t.Errorf("missing %s", required)
		}
	}
	for _, unsafe := range []string{"Environment=", "EnvironmentFile=", "--recovery-file", "--credential-file", "--confirm-plan", "--skip-incomplete", "/bin/sh", "User=root"} {
		if strings.Contains(service, unsafe) {
			t.Errorf("unexpected job override %q", unsafe)
		}
	}
	_, tail, ok := strings.Cut(service, "ExecStart=/usr/local/bin/codename-agent backup ")
	line, _, _ := strings.Cut(tail, "\n")
	parsed, err := parseSchedule(strings.Fields(strings.ReplaceAll(line, "%i", "example")))
	if !ok || err != nil || parsed.action != "run" || parsed.dir != "/var/lib/codename-workload-backups/job-example/schedule" {
		t.Fatal("service does not start the reviewed job")
	}
	for _, required := range []string{"Persistent=true", "OnCalendar=*-*-* *:00/15:00 UTC", "OnCalendar=*-*-* 23:59:00 UTC", "WantedBy=timers.target"} {
		if !strings.Contains(timer, required+"\n") {
			t.Errorf("missing %s", required)
		}
	}
}

func TestScheduleReusesManualDailyCaptureWithoutRepeatOrTrustDrift(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	created := f.owner.capture(t, f.now)
	f.remote.Prefix = "different"
	packet := f.run(false)
	if packet.Pending != 1 || packet.Success != nil || packet.Captured.ID != created.ID || f.owner.writes != 1 {
		t.Fatal("rewrote same-day archive or recorded unapproved storage")
	}
	f.remote.Prefix = "team/archive"
	resumed := f.run(true)
	if resumed.Success == nil || resumed.Success.ID != created.ID || f.owner.writes != 1 {
		t.Fatal("did not reuse approved capture")
	}
}

func TestScheduleKeepsUploadingPriorCapturesWhenNewDumpFails(t *testing.T) {
	f := newScheduleFixture(t, "postgresql")
	f.approve(true)
	f.outage = true
	yesterday := f.run(false)
	f.now = f.now.Add(24 * time.Hour)
	f.outage = false
	f.captureError = true
	failed := f.run(false)
	if failed.Phase != "capture-failed" || failed.Pending != 0 || failed.Success == nil || failed.Success.ID != yesterday.Captured.ID {
		t.Fatal("failed dump blocked a verified upload or reported a successful new capture")
	}
	f.captureError = false
	if f.run(true).Success.ID == yesterday.Captured.ID {
		t.Fatal("new dump was not retried")
	}
}

func TestScheduleBatchesGiveEveryArchiveARetry(t *testing.T) {
	var record scheduleRecord
	for i := byte(1); i <= 11; i++ {
		record.Pending = append(record.Pending, scheduleArchive{ID: work.Digest{i}.String()})
	}
	seen := map[string]bool{}
	for range 4 {
		batch := record.uploadBatch()
		if len(batch) != 4 || batch[0].ID != record.Pending[len(record.Pending)-1].ID {
			t.Fatal("unbounded batch or delayed newest backup")
		}
		for _, archive := range batch {
			seen[archive.ID] = true
		}
	}
	if len(seen) != len(record.Pending) {
		t.Fatal("older archive starved")
	}
}
