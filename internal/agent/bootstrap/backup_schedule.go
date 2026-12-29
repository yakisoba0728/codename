package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/codename-dev/codename/internal/platform/update"
)

var (
	errSchedule         = errors.New("check the private job directory, signed schedule and backup keys")
	errScheduleExists   = errors.New("a job already exists here. Use another empty private job directory")
	errScheduleBusy     = errors.New("this backup job is already running")
	errScheduleRemote   = errors.New("check the verified workload-archive tool, approved S3 destination and credential file")
	errScheduleUpload   = errors.New("ciphertext upload not confirmed. The next run will retry the same archive")
	errScheduleReview   = errors.New("inspect the incomplete day and writer before using --skip-incomplete YYYY-MM-DD")
	errScheduleClock    = errors.New("check the host UTC clock before running this job")
	errScheduleReported = errors.New("scheduled backup failure reported")
)

type scheduleCommand struct {
	action, dir, at, credential, skip string
	local, pending                    bool
	create                            backupCommand
}

type scheduleRuntime struct {
	now      func() time.Time
	capture  func(context.Context, backupCommand) error
	transfer func(context.Context, schedulePlan, string) ([]byte, error)
}

func nodeScheduleRuntime() scheduleRuntime {
	return scheduleRuntime{
		now:      func() time.Time { return time.Now().UTC() },
		capture:  func(ctx context.Context, cmd backupCommand) error { return cmd.run(ctx) },
		transfer: invokeWorkloadArchive,
	}
}

func parseSchedule(args []string) (scheduleCommand, error) {
	var s scheduleCommand
	if len(args) == 0 {
		return s, errUsage
	}
	s.action = args[0]
	fs := flag.NewFlagSet(s.action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&s.dir, "job-dir", "", "")
	switch s.action {
	case "schedule":
		s.create.action = "create"
		s.create.bindWorkload(fs)
		s.create.daily = true
		fs.StringVar(&s.create.dir, "state-dir", "", "")
		fs.StringVar(&s.create.keyDir, "key-dir", "", "")
		fs.StringVar(&s.create.store, "directory", "", "")
		fs.Int64Var(&s.create.limit, "max-bytes", 32<<30, "")
		fs.StringVar(&s.at, "at", "", "")
		fs.StringVar(&s.credential, "credential-file", "", "")
		fs.BoolVar(&s.local, "local-only", false, "")
	case "run":
		fs.StringVar(&s.skip, "skip-incomplete", "", "")
	case "status":
		fs.BoolVar(&s.pending, "pending", false, "")
	default:
		return s, errUsage
	}
	if err := fs.Parse(args[1:]); err != nil {
		return s, err
	}
	if fs.NArg() != 0 || !schedulePath(s.dir) {
		return s, errUsage
	}
	if s.skip != "" {
		if _, err := time.Parse(time.DateOnly, s.skip); err != nil {
			return s, errUsage
		}
	}
	if s.action == "schedule" {
		err := s.validate()
		return s, err
	}
	return s, nil
}

func schedulePath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != string(filepath.Separator)
}

func (s *scheduleCommand) validate() error {
	c := &s.create
	at, err := time.Parse("15:04", s.at)
	if err != nil || at.Format("15:04") != s.at || s.local == (s.credential != "") ||
		!c.daily || c.limit < 1 || c.limit > 1<<40 || c.validateWorkload() != nil {
		return errUsage
	}
	dirs := []string{s.dir, c.dir, c.store, c.keyDir}
	if !s.local {
		if !schedulePath(s.credential) {
			return errUsage
		}
		dirs = append(dirs, filepath.Dir(s.credential))
	}
	for i, dir := range dirs {
		if !schedulePath(dir) {
			return errUsage
		}
		for _, previous := range dirs[:i] {
			if !backupDirsSeparate(dir, previous) {
				return errUsage
			}
		}
	}
	return nil
}

func runBackupSchedule(ctx context.Context, args []string, output io.Writer, runtime scheduleRuntime) int {
	s, err := parseSchedule(args)
	if err != nil {
		_, _ = fmt.Fprintln(output, backupUsage)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Hour)
	defer cancel()
	if err := s.execute(ctx, output, runtime); err != nil {
		// A failed run reports its persisted state as a single JSON document.
		if !errors.Is(err, errScheduleReported) {
			_, _ = fmt.Fprintln(output, scheduleFailure(err))
		}
		return 1
	}
	return 0
}

func scheduleFailure(err error) string {
	for _, known := range []error{errScheduleBusy, errScheduleExists, errScheduleReview, errScheduleClock, errScheduleRemote, errScheduleUpload, errSchedule} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return backupFailure(err)
}

func (s scheduleCommand) execute(ctx context.Context, output io.Writer, runtime scheduleRuntime) error {
	if !privateBackupDir(s.dir) {
		return errSchedule
	}
	dir, err := update.OpenStateDirectory(s.dir)
	if err != nil {
		return errSchedule
	}
	defer func() { _ = dir.Close() }()
	if s.action != "status" && update.TryExclusiveLock(dir) != nil {
		return errScheduleBusy
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return errSchedule
	}
	defer func() { _ = root.Close() }()
	job := scheduledBackup{runtime: runtime, root: root, dir: dir}
	if !job.matches(s.dir) {
		return errSchedule
	}
	if s.action == "schedule" {
		return job.configure(ctx, s, output)
	}
	if err := job.load(s.dir, s.action == "run"); err != nil {
		return err
	}
	defer job.keys.destroy()
	if s.action == "status" {
		return job.writeReport(output, "", nil, s.pending)
	}
	return job.run(ctx, output, s.skip)
}

// The reviewed snapshot is obtained through the same journal, Docker writer
// lock and first-party plan builder as a manual --if-due capture.
func (r scheduleRuntime) review(ctx context.Context, cmd backupCommand) (nodeBackupPlan, error) {
	var out bytes.Buffer
	cmd.dryRun, cmd.confirm, cmd.output = true, "", &out
	if err := r.capture(ctx, cmd); err != nil {
		return nodeBackupPlan{}, err
	}
	var review struct {
		Plan    nodeBackupPlan `json:"plan"`
		Confirm string         `json:"confirmPlan"`
	}
	if jsonv2.Unmarshal(out.Bytes(), &review, jsonv2.RejectUnknownMembers(true)) != nil ||
		review.Confirm != review.Plan.digest() || !review.Plan.DailyUTC || review.Plan.Action != "create" {
		return nodeBackupPlan{}, errLocalConfirmation
	}
	return review.Plan, nil
}

func (j *scheduledBackup) configure(ctx context.Context, s scheduleCommand, output io.Writer) error {
	if _, err := j.root.Lstat(scheduleFile); !errors.Is(err, os.ErrNotExist) {
		return errScheduleExists
	}
	capture, err := j.runtime.review(ctx, s.create)
	if err != nil {
		return err
	}
	j.keys, err = readBackupKeys(s.create.keyDir, "", true)
	if err != nil {
		return err
	}
	defer j.keys.destroy()
	p := schedulePlan{Directory: s.dir, Node: s.create.dir, Keys: s.create.keyDir, At: s.at, Capture: capture, Credential: s.credential}
	if !s.local {
		p.Destination, err = j.runtime.inspect(ctx, p, j.keys)
		if err != nil {
			return err
		}
	}
	if capture.KeyFingerprint != j.keys.fingerprint() {
		return errLocalKeys
	}
	id := p.digest()
	if s.create.dryRun {
		return json.NewEncoder(output).Encode(map[string]any{"schedule": p, "confirmPlan": id})
	}
	if id != s.create.confirm {
		return errLocalConfirmation
	}
	j.record = scheduleRecord{Plan: p, ID: id, ApprovedAt: j.runtime.now().UTC(), Phase: "configured"}
	if err := j.save(true); err != nil {
		return err
	}
	return j.report(output, "", nil)
}
