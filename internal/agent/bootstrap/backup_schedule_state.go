package bootstrap

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	scheduleFile    = "schedule.json"
	scheduleMaxSize = 1 << 20
	maxPending      = 4096
)

// The plan covers the exact --if-due capture digest, directories, UTC window
// and approved storage coordinates. Credential contents never enter it.
type schedulePlan struct {
	Directory   string                            `json:"jobDirectory"`
	Node        string                            `json:"stateDirectory"`
	Keys        string                            `json:"keyDirectory"`
	At          string                            `json:"atUTC"`
	Capture     nodeBackupPlan                    `json:"capture"`
	Credential  string                            `json:"credentialFile,omitempty"`
	Destination *backupstream.WorkloadDestination `json:"destination,omitempty"`
}

func (p schedulePlan) digest() string {
	raw, _ := json.Marshal(p)
	return work.Digest(sha256.Sum256(append([]byte("codename/node-backup-schedule/1\x00"), raw...))).String()
}

func (p schedulePlan) command() backupCommand {
	src := p.Capture.Applied
	c := backupCommand{action: "create", dir: p.Node, store: p.Capture.Directory, keyDir: p.Keys, kind: p.Capture.Kind,
		daily: true, limit: p.Capture.MaxBytes, confirm: p.Capture.digest()}
	c.selection.Environment, c.selection.Application, c.selection.Claim = src.Environment, src.Application, src.Claim
	c.selection.Database = src.Database
	return c
}

func (p schedulePlan) validate() error {
	c := scheduleCommand{action: "schedule", dir: p.Directory, at: p.At, credential: p.Credential,
		local: p.Credential == "", create: p.command()}
	return c.validate()
}

type scheduleArchive struct {
	ID      string    `json:"id"`
	Created time.Time `json:"createdAt"`
	Size    int64     `json:"bytes"`
}

type scheduleSuccess struct {
	scheduleArchive
	Completed time.Time `json:"completedAt"`
}

// Keep the approval and mutable receipt queue in one signed file. Losing or
// corrupting the file never silently initializes a new job with no backlog.
type scheduleRecord struct {
	Plan         schedulePlan      `json:"schedule"`
	ID           string            `json:"jobId"`
	ApprovedAt   time.Time         `json:"approvedAt"`
	Phase        string            `json:"phase"`
	Reason       string            `json:"reason,omitempty"`
	RetryFrom    string            `json:"retryFrom,omitempty"`
	Attempt      time.Time         `json:"lastAttemptAt,omitzero"`
	Active       time.Time         `json:"captureStartedAt,omitzero"`
	IncompleteID string            `json:"incompleteId,omitempty"`
	Skipped      string            `json:"skippedDay,omitempty"`
	SkippedID    string            `json:"skippedId,omitempty"`
	Latest       *scheduleArchive  `json:"lastCapture,omitempty"`
	Success      *scheduleSuccess  `json:"lastSuccess,omitempty"`
	Pending      []scheduleArchive `json:"pending,omitempty"`
	Signature    []byte            `json:"signature,omitempty"`
}

func (r scheduleRecord) message() []byte {
	r.Signature = nil
	raw, _ := json.Marshal(r)
	return append([]byte("codename/node-backup-job-state/1\x00"), raw...)
}

type scheduledBackup struct {
	root    *os.Root
	dir     *os.File
	keys    backupKeys
	record  scheduleRecord
	runtime scheduleRuntime
}

func (j *scheduledBackup) matches(path string) bool {
	info, err := j.dir.Stat()
	if err != nil {
		return false
	}
	pinned, err := j.root.Stat(".")
	if err != nil || !os.SameFile(info, pinned) {
		return false
	}
	current, err := os.Lstat(path)
	return err == nil && os.SameFile(info, current) && privateBackupDir(path)
}

func (j *scheduledBackup) load(dir string, write bool) error {
	raw, err := backupstream.ReadFile(j.root, scheduleFile, scheduleMaxSize)
	if err != nil || jsonv2.Unmarshal(raw, &j.record, jsonv2.RejectUnknownMembers(true)) != nil {
		return errSchedule
	}
	r := &j.record
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, canonical) || r.Plan.Directory != dir || r.Plan.validate() != nil ||
		(r.Plan.Destination == nil) != (r.Plan.Credential == "") || r.ID != r.Plan.digest() || len(r.Pending) > maxPending {
		return errSchedule
	}
	public, err := readBackupPublic(r.Plan.Keys)
	if err != nil || public.fingerprint() != r.Plan.Capture.KeyFingerprint ||
		!ed25519.Verify(public.public, r.message(), r.Signature) {
		return errSchedule
	}
	if !write {
		j.keys = public
		return nil
	}
	keys, err := readBackupKeys(r.Plan.Keys, "", true)
	if err != nil || public.fingerprint() != keys.fingerprint() {
		keys.destroy()
		return errLocalKeys
	}
	j.keys = keys
	return nil
}

func (j *scheduledBackup) save(first bool) error {
	r := &j.record
	if !j.matches(r.Plan.Directory) || r.ID != r.Plan.digest() || len(r.Pending) > maxPending {
		return errSchedule
	}
	sig, err := j.keys.sign(r.message())
	if err != nil {
		return err
	}
	r.Signature = sig
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > scheduleMaxSize {
		return errSchedule
	}
	if first {
		err = backupstream.PublishFile(j.root, scheduleFile, raw)
	} else {
		err = update.WriteFile(filepath.Join(r.Plan.Directory, scheduleFile), raw, 0o600)
	}
	if err != nil {
		return errSchedule
	}
	return nil
}

func (j *scheduledBackup) report(output io.Writer, result string, problem error) error {
	return j.writeReport(output, result, problem, false)
}

// Exclude host paths, the database name, addresses, CLI output and raw errors
// from both the status response and the systemd journal. A retired job may
// have several archives to transfer by hand. Only an explicit status request
// prints that list, after verification of the signed job.
func (j *scheduledBackup) writeReport(output io.Writer, result string, problem error, pending bool) error {
	r := j.record
	status := map[string]any{"jobId": r.ID, "phase": r.Phase, "atUTC": r.Plan.At, "kind": r.Plan.Capture.Kind,
		"agentId": r.Plan.Capture.Agent, "claimId": r.Plan.Capture.Applied.Claim, "generation": r.Plan.Capture.Applied.Generation,
		"approvedAt": r.ApprovedAt, "lastCapture": r.Latest, "lastSuccess": r.Success, "pendingCount": len(r.Pending), "storage": "local"}
	if result != "" {
		status["result"] = result
	}
	if !r.Attempt.IsZero() {
		status["lastAttemptAt"] = r.Attempt
	}
	if r.Plan.Destination != nil {
		status["storage"], status["destinationDigest"] = "s3", r.Plan.Destination.Digest()
	}
	if len(r.Pending) != 0 {
		status["oldestPending"] = r.Pending[0]
	}
	if pending {
		status["pending"] = append([]scheduleArchive{}, r.Pending...)
	}
	if !r.Active.IsZero() {
		status["captureStartedAt"], status["incompleteId"] = r.Active, r.IncompleteID
	}
	if r.Skipped != "" {
		status["skippedDay"] = r.Skipped
		status["skippedId"] = r.SkippedID
	}
	if problem != nil {
		status["reason"] = scheduleFailure(problem)
	} else if r.Reason != "" {
		status["reason"] = r.Reason
	}
	if err := json.NewEncoder(output).Encode(status); err != nil {
		return errSchedule
	}
	if problem != nil {
		return errScheduleReported
	}
	return nil
}
