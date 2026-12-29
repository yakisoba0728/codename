package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/work"
)

const workloadArchiveProgram = "/usr/local/bin/codename-server"

// The node process does not link the storage SDK or read the credential
// file. Use only a fixed native executable, an exact argv and no ambient env.
func workloadArchiveArgs(p schedulePlan, id string) ([]string, error) {
	if p.Credential == "" || p.validate() != nil {
		return nil, errScheduleRemote
	}
	args := []string{"workload-archive", "inspect", "--directory", p.Capture.Directory,
		"--credential-file", p.Credential, "--verification-key-file", filepath.Join(p.Keys, backupSignerFile),
		"--max-bytes", strconv.FormatInt(p.Capture.MaxBytes, 10)}
	if id == "" {
		return args, nil
	}
	if _, ok := backupstream.ParseDigest(id); !ok || p.Destination == nil {
		return nil, errScheduleRemote
	}
	args[1] = "upload"
	return append(args, "--id", id, "--destination-digest", p.Destination.Digest()), nil
}

func invokeWorkloadArchive(ctx context.Context, p schedulePlan, id string) ([]byte, error) {
	args, err := workloadArchiveArgs(p, id)
	if err != nil {
		return nil, err
	}
	budget := 30 * time.Second
	if id != "" {
		budget = 4*time.Hour + time.Minute
	}
	program, err := execargv.Approve(execargv.Policy{
		Path: workloadArchiveProgram, Directory: p.Directory, Env: []string{"TZ=UTC"}, Timeout: budget, MaxOutput: 8192,
		AllowArgs: func(got []string) bool { return slices.Equal(got, args) },
	})
	if err != nil {
		return nil, errScheduleRemote
	}
	output, err := program.Run(ctx, nil, args...)
	defer clear(output.Stderr)
	if err != nil {
		clear(output.Stdout)
		return nil, errScheduleRemote
	}
	return output.Stdout, nil
}

func (r scheduleRuntime) inspect(ctx context.Context, p schedulePlan, keys backupKeys) (*backupstream.WorkloadDestination, error) {
	raw, err := r.transfer(ctx, p, "")
	defer clear(raw)
	var reply struct {
		Destination backupstream.WorkloadDestination `json:"destination"`
		Digest      string                           `json:"destinationDigest"`
	}
	if err != nil || json.Unmarshal(raw, &reply, json.RejectUnknownMembers(true)) != nil {
		return nil, errScheduleRemote
	}
	d := reply.Destination
	if d.Digest() != reply.Digest || d.Installation != p.Capture.Applied.Installation || d.Organization != p.Capture.Applied.Organization ||
		d.KeySHA256 != work.Digest(sha256.Sum256(keys.public)).String() || d.Endpoint == "" || d.Region == "" || d.Bucket == "" || d.Prefix == "" {
		return nil, errScheduleRemote
	}
	return &d, nil
}

func (r scheduleRuntime) upload(ctx context.Context, p schedulePlan, pending scheduleArchive) error {
	raw, err := r.transfer(ctx, p, pending.ID)
	defer clear(raw)
	var reply struct {
		Action string `json:"action"`
		ID     string `json:"id"`
		Size   int64  `json:"bytes"`
		Status string `json:"status"`
		Digest string `json:"destinationDigest"`
	}
	if err != nil || json.Unmarshal(raw, &reply, json.RejectUnknownMembers(true)) != nil ||
		reply.Action != "upload" || reply.ID != pending.ID || reply.Size != pending.Size ||
		reply.Status != "ciphertext-verified" || reply.Digest != p.Destination.Digest() {
		return errScheduleUpload
	}
	return nil
}
