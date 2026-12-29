package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"time"

	dockerexec "github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/work"
)

type localBackup struct {
	cmd     backupCommand
	state   nodeState
	keys    backupKeys
	objects *backupstream.DirectoryObjects
	archive *backupstream.Archive
}

// Bind both the approval and the operator-visible summary to the applied
// revision. No credential bytes, private paths, or secret versions appear.
type backupBinding struct {
	Installation, Organization, Target, Environment, Application, Resource, Revision, Claim work.ID
	Generation                                                                              work.Generation
	Fence                                                                                   work.ResourceFence
	Instance                                                                                uint64
	ImageSHA256                                                                             string
	Database                                                                                string `json:",omitempty"`
}

func bindBackup(o work.BackupOrigin) backupBinding {
	return backupBinding{Installation: o.Installation, Organization: o.Organization, Target: o.Target, Environment: o.Environment, Application: o.Application, Resource: o.Resource, Revision: o.Revision, Claim: o.Claim, Generation: o.Generation, Fence: o.Fence, Instance: o.Instance, ImageSHA256: o.Image.String(), Database: o.Database}
}

type nodeBackupPlan struct {
	Action, Kind, Directory, KeyFingerprint  string
	Agent                                    work.ID
	Enrollment, Trust                        uint64
	Applied                                  backupBinding
	Source                                   *backupBinding `json:",omitempty"`
	Archive, Manifest, NewDatabase, NewClaim string         `json:",omitempty"`
	MaxBytes                                 int64
	DailyUTC, PauseWriter                    bool
}

func (b *localBackup) plan(active work.BackupOrigin, m *backupstream.Manifest) nodeBackupPlan {
	c := b.cmd
	plan := nodeBackupPlan{Action: c.action, Kind: c.kind, Directory: c.store, KeyFingerprint: b.keys.fingerprint(), Agent: b.state.session.AgentID,
		Enrollment: b.state.session.EnrollmentGeneration, Trust: b.state.session.TrustGeneration, Applied: bindBackup(active), MaxBytes: c.limit,
		DailyUTC: c.daily, PauseWriter: c.action == "create" && c.kind == "volume", NewDatabase: c.newDatabase}
	if c.newClaim != (work.ID{}) {
		plan.NewClaim = c.newClaim.String()
	}
	if m != nil {
		source := bindBackup(*m.Workload)
		plan.Source, plan.Archive, plan.Manifest = &source, m.Digest.String(), m.EncryptedDigest.String()
	}
	return plan
}

func (p nodeBackupPlan) digest() string {
	raw, _ := json.Marshal(p)
	return work.Digest(sha256.Sum256(append([]byte("codename/node-backup-plan/1\x00"), raw...))).String()
}

func (b *localBackup) review(p nodeBackupPlan) error {
	if b.cmd.dryRun {
		return json.NewEncoder(b.cmd.output).Encode(struct {
			Plan    nodeBackupPlan `json:"plan"`
			Confirm string         `json:"confirmPlan"`
		}{p, p.digest()})
	}
	if p.digest() != b.cmd.confirm {
		return errLocalConfirmation
	}
	return nil
}

type backupResult struct {
	Status      string         `json:"status"`
	ID          string         `json:"id"`
	Size        int64          `json:"bytes"`
	Created     time.Time      `json:"createdAt"`
	Source      *backupBinding `json:"source,omitempty"`
	NewDatabase string         `json:"newDatabase,omitempty"`
	NewClaim    string         `json:"newClaim,omitempty"`
}

func (b *localBackup) report(status string, m backupstream.Manifest) error {
	source := bindBackup(*m.Workload)
	r := backupResult{Status: status, ID: m.Digest.String(), Size: m.Size, Created: m.CreatedAt, Source: &source, NewDatabase: b.cmd.newDatabase}
	if b.cmd.newClaim != (work.ID{}) {
		r.NewClaim = b.cmd.newClaim.String()
	}
	return json.NewEncoder(b.cmd.output).Encode(r)
}

func (b *localBackup) create(ctx context.Context, source backupstream.WorkloadDump, held func() error, now time.Time) error {
	p := b.plan(source.Origin, nil)
	if err := b.review(p); err != nil || b.cmd.dryRun {
		return err
	}
	if b.cmd.daily {
		if b.cmd.beforeDaily != nil {
			if err := b.cmd.beforeDaily(now); err != nil {
				return err
			}
		}
		due, err := b.due(ctx, p, now)
		if !due || err != nil {
			return err
		}
	}
	m, err := b.archive.CreateWorkload(ctx, source, now, b.keys.recipient, b.keys.sign)
	if err != nil {
		return errors.Join(err, held(), b.objects.Abort())
	}
	if err = b.archive.SealWorkload(ctx, m, b.trust(), b.keys.sign); err != nil {
		return errors.Join(errLocalIntegrity, held(), b.report("captured-transfer-failed", m))
	}
	if err = held(); err != nil {
		return errors.Join(err, b.report("captured-writer-held", m))
	}
	if b.cmd.daily {
		if err = b.record(p, m); err != nil {
			return errors.Join(err, b.report("captured-receipt-failed", m))
		}
	}
	return b.report("created", m)
}

func (b *localBackup) trust() backupstream.WorkloadTrust {
	s := b.state.session
	return backupstream.WorkloadTrust{Installation: s.InstallationID, Organization: s.OrganizationID, Key: b.keys.public}
}

// Only older archives and interrupted captures need this local step. The
// storage process never receives either the signing seed or recovery key.
func (b *localBackup) prepareUpload(ctx context.Context) error {
	m, err := b.load(ctx, b.cmd.id)
	if err != nil {
		return err
	}
	signer, err := readBackupKeys(b.cmd.keyDir, "", true)
	if err != nil {
		return errLocalKeys
	}
	defer signer.destroy()
	if b.archive.SealWorkload(ctx, m, b.trust(), signer.sign) != nil {
		return errLocalIntegrity
	}
	return b.report("ready-for-upload", m)
}

func (b *localBackup) load(ctx context.Context, id work.Digest) (backupstream.Manifest, error) {
	session := b.state.session
	m, err := b.archive.LoadManifest(ctx, id, session.InstallationID, b.keys.public, b.keys.recovery)
	if err != nil || m.Workload == nil || m.Workload.Organization != session.OrganizationID {
		return backupstream.Manifest{}, errLocalIntegrity
	}
	return m, nil
}

type inspectBackup func(context.Context, io.Reader) error

func (f inspectBackup) Restore(ctx context.Context, src io.Reader) error { return f(ctx, src) }

func (b *localBackup) verify(ctx context.Context) error {
	m, err := b.load(ctx, b.cmd.id)
	if err != nil {
		return err
	}
	inspect := inspectBackup(func(ctx context.Context, r io.Reader) error {
		if m.Volume != nil {
			return dockerexec.VerifyVolume(ctx, r, *m.Volume)
		}
		return dockerexec.VerifyDatabase(r)
	})
	if err = b.archive.ReadWorkload(ctx, m, *m.Workload, b.keys.public, b.keys.recovery, inspect); err != nil {
		return errLocalIntegrity
	}
	return b.report("verified", m)
}

type freshRestore interface {
	backupstream.RestoreTarget
	PreflightRestore(context.Context, io.Reader) error
}

func (b *localBackup) restore(ctx context.Context, workload *dockerexec.BackupWorkload) error {
	m, err := b.load(ctx, b.cmd.id)
	if err != nil {
		return err
	}
	var target freshRestore
	switch {
	case m.Volume != nil && b.cmd.kind == "volume":
		target, err = workload.NewClaimRestore(*m.Workload, *m.Volume, b.cmd.newClaim)
	case m.Volume == nil && b.cmd.kind == "postgresql":
		target, err = workload.NewDatabaseRestore(*m.Workload, b.cmd.newDatabase)
	default:
		return errLocalTarget
	}
	if err != nil {
		return errLocalTarget
	}
	return b.restoreReviewed(ctx, m, workload.Origin(), target)
}

func (b *localBackup) restoreReviewed(ctx context.Context, m backupstream.Manifest, active work.BackupOrigin, target freshRestore) error {
	p := b.plan(active, &m)
	read := func(dst backupstream.RestoreTarget) error {
		return b.archive.ReadWorkload(ctx, m, *m.Workload, b.keys.public, b.keys.recovery, dst)
	}
	if b.cmd.dryRun {
		if err := read(inspectBackup(target.PreflightRestore)); err != nil {
			return errors.Join(err, errLocalTarget)
		}
		return b.review(p)
	}
	if err := b.review(p); err != nil {
		return err
	}
	if err := read(target); err != nil {
		return errors.Join(err, errLocalTarget)
	}
	return b.report("restored", m)
}

func (b *localBackup) list(ctx context.Context) error {
	dir, err := b.objects.Root.Open(".")
	if err != nil {
		return errLocalArchive
	}
	defer func() { _ = dir.Close() }()
	for {
		entries, err := dir.ReadDir(64)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errLocalArchive
		}
		for _, entry := range entries {
			id, valid := backupstream.ParseDigest(entry.Name())
			if !entry.IsDir() || !valid {
				continue
			}
			if err := b.listArchive(ctx, id); err != nil {
				return err
			}
		}
	}
}

func (b *localBackup) listArchive(ctx context.Context, id work.Digest) error {
	published, err := b.objects.Committed(id)
	if err != nil {
		return errLocalArchive
	}
	if !published {
		return nil
	}
	m, err := b.load(ctx, id)
	if err != nil {
		return err
	}
	return b.report("manifest-authenticated", m)
}
