package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	dockerexec "github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/agent/journal"
	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/work"
)

const backupUsage = `usage: codename-agent backup init --key-dir DIR --recovery-file FILE
       codename-agent backup create --state-dir NODE --directory STORE --key-dir DIR --kind postgresql|volume --environment-id UUID --application-id UUID --claim-id UUID [--database postgres] [--if-due] (--dry-run | --confirm-plan SHA256)
       codename-agent backup schedule --job-dir JOB --at HH:MM (--local-only | --credential-file S3_JSON) --state-dir NODE --directory STORE --key-dir DIR --kind postgresql|volume --environment-id UUID --application-id UUID --claim-id UUID [--database postgres] (--dry-run | --confirm-plan SHA256)
       codename-agent backup run --job-dir JOB [--skip-incomplete YYYY-MM-DD]
       codename-agent backup status --job-dir JOB [--pending]
       codename-agent backup verify --state-dir NODE --directory STORE --key-dir DIR --recovery-file FILE --id ARCHIVE
       codename-agent backup prepare-upload --state-dir NODE --directory STORE --key-dir DIR --recovery-file FILE --id ARCHIVE
       codename-agent backup list --state-dir NODE --directory STORE --key-dir DIR --recovery-file FILE
       codename-agent backup restore --state-dir NODE --directory STORE --key-dir DIR --recovery-file FILE --id ARCHIVE --kind postgresql|volume --environment-id UUID --application-id UUID --claim-id UUID (--new-database NAME | --new-claim-id UUID) (--dry-run | --confirm-plan SHA256)
Use private, separate 0700 directories. Volume capture pauses its writer. --if-due captures at most once per UTC day per approved plan. Schedule saves a signed daily plan in UTC. Invoke run from a timer to capture and retry pending transfers. No timer is installed. --max-bytes limits ciphertext per archive (default 32 GiB, maximum 1 TiB).`

type backupCommand struct {
	action, dir, store, keyDir, recovery, kind, confirm, newDatabase string
	selection                                                        dockerexec.BackupSelection
	newClaim                                                         work.ID
	id                                                               work.Digest
	limit                                                            int64
	dryRun, daily                                                    bool
	beforeDaily                                                      func(time.Time) error
	output                                                           io.Writer
}

func parseBackupCommand(args []string, out io.Writer) (backupCommand, error) {
	var c backupCommand
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return c, flag.ErrHelp
	}
	c.action, c.output = args[0], out
	f := flag.NewFlagSet(c.action, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&c.keyDir, "key-dir", "", "")
	if c.action != "create" {
		f.StringVar(&c.recovery, "recovery-file", "", "")
	}
	if c.action != "init" {
		f.StringVar(&c.dir, "state-dir", "", "")
		f.StringVar(&c.store, "directory", "", "")
		f.Int64Var(&c.limit, "max-bytes", 32<<30, "")
	}
	var id string
	if c.action == "verify" || c.action == "restore" || c.action == "prepare-upload" {
		f.StringVar(&id, "id", "", "")
	}
	switch c.action {
	case "create", "restore":
		c.bindWorkload(f)
	case "init", "list", "verify", "prepare-upload":
	default:
		return c, errUsage
	}
	if err := f.Parse(args[1:]); err != nil {
		return c, err
	}
	if f.NArg() != 0 || c.keyDir == "" || (c.action != "create" && c.recovery == "") {
		return c, errUsage
	}
	if c.action == "init" {
		return c, nil
	}
	if c.store == "" || c.dir == "" || c.limit <= 0 || c.limit > 1<<40 {
		return c, errUsage
	}
	if c.action == "verify" || c.action == "restore" || c.action == "prepare-upload" {
		var ok bool
		if c.id, ok = backupstream.ParseDigest(id); !ok {
			return c, errUsage
		}
	}
	if c.action == "create" || c.action == "restore" {
		err := c.validateWorkload()
		return c, err
	}
	return c, nil
}

func (c *backupCommand) bindWorkload(f *flag.FlagSet) {
	f.StringVar(&c.kind, "kind", "", "")
	f.TextVar(&c.selection.Environment, "environment-id", work.ID{}, "")
	f.TextVar(&c.selection.Application, "application-id", work.ID{}, "")
	f.TextVar(&c.selection.Claim, "claim-id", work.ID{}, "")
	f.BoolVar(&c.dryRun, "dry-run", false, "")
	f.StringVar(&c.confirm, "confirm-plan", "", "")
	if c.action == "create" {
		f.StringVar(&c.selection.Database, "database", "", "")
		f.BoolVar(&c.daily, "if-due", false, "")
	} else {
		f.StringVar(&c.newDatabase, "new-database", "", "")
		f.TextVar(&c.newClaim, "new-claim-id", work.ID{}, "")
	}
}

func (c *backupCommand) validateWorkload() error {
	s := &c.selection
	if s.Application == (work.ID{}) || s.Environment == (work.ID{}) || s.Claim == (work.ID{}) || c.dryRun == (c.confirm != "") {
		return errUsage
	}
	switch c.kind {
	case "postgresql":
		if s.Database == "" {
			s.Database = "postgres"
		}
		if !work.ValidBackupDatabase(s.Database) || c.newClaim != (work.ID{}) {
			return errUsage
		}
		if c.action == "restore" && (!work.ValidBackupDatabase(c.newDatabase) || c.newDatabase == "postgres") {
			return errUsage
		}
	case "volume":
		if s.Database != "" || c.newDatabase != "" || c.action == "restore" && (c.newClaim == (work.ID{}) || c.newClaim == s.Claim) {
			return errUsage
		}
	default:
		return errUsage
	}
	return nil
}

func runNodeBackup(ctx context.Context, args []string, output io.Writer) int {
	if len(args) > 0 && (args[0] == "schedule" || args[0] == "run" || args[0] == "status") {
		return runBackupSchedule(ctx, args, output, nodeScheduleRuntime())
	}
	cmd, err := parseBackupCommand(args, output)
	if err != nil {
		_, _ = fmt.Fprintln(output, backupUsage)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	if err = cmd.run(ctx); err != nil {
		_, _ = fmt.Fprintln(output, backupFailure(err))
		return 2
	}
	return 0
}

// Never print SDK, SQL, key file, state file or parser errors verbatim.
func backupFailure(err error) string {
	for _, known := range []error{dockerexec.ErrWritersHeld, dockerexec.ErrDatabaseCleanup, dockerexec.ErrDatabaseBackup, backupstream.ErrArchiveSize, errLocalConfirmation, errLocalIntegrity, errLocalTarget, errLocalKeys, errLocalArchive, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "node backup operation failed"
}

func (c backupCommand) run(ctx context.Context) error {
	if c.action == "init" {
		if err := initBackupKeys(c.keyDir, c.recovery); err != nil {
			return errLocalKeys
		}
		return json.NewEncoder(c.output).Encode(map[string]string{"status": "created", "keys": "keep recovery identity offline"})
	}
	state, err := (nodeCommand{dir: c.dir}).load()
	if err != nil || state.setup.Role != "workload" || state.phase() != "enrolled" {
		return errLocalTarget
	}
	if !c.validDirectories() {
		return errLocalArchive
	}
	keys, err := readBackupKeys(c.keyDir, c.recovery, c.action == "create")
	if err != nil {
		return errLocalKeys
	}
	defer keys.destroy()
	root, err := os.OpenRoot(c.store)
	if err != nil {
		return errLocalArchive
	}
	defer func() { _ = root.Close() }()
	objects := &backupstream.DirectoryObjects{Root: root}
	archive, err := backupstream.NewArchive(objects, c.store, c.limit)
	if err != nil {
		return errLocalArchive
	}
	op := localBackup{cmd: c, state: state, keys: keys, objects: objects, archive: archive}
	switch c.action {
	case "list":
		return op.list(ctx)
	case "verify":
		return op.verify(ctx)
	case "prepare-upload":
		return op.prepareUpload(ctx)
	default:
		return op.withWorkload(ctx)
	}
}

func (c backupCommand) validDirectories() bool {
	if !privateBackupDir(c.store) || !backupDirsSeparate(c.store, c.keyDir) || !backupDirsSeparate(c.store, c.dir) {
		return false
	}
	return c.recovery == "" || backupDirsSeparate(c.store, filepath.Dir(c.recovery))
}

func (b *localBackup) withWorkload(ctx context.Context) error {
	s := b.state.session
	history, err := journal.OpenAppliedHistory(ctx, s.Journal, s.AgentID)
	if err != nil {
		return errLocalTarget
	}
	defer func() { _ = history.Close() }()
	target := work.TargetRef{Kind: work.RuntimeDocker, TargetID: s.TargetID, AgentID: s.AgentID}
	executor, err := dockerexec.OpenUnixSocket(b.state.setup.DockerSocket, s.InstallationID, target, dockerexec.Options{Journal: history, StateDirectory: b.cmd.dir})
	if err != nil {
		return errLocalTarget
	}
	defer func() { _ = executor.Close() }()
	selection := b.cmd.selection
	selection.Organization = s.OrganizationID
	workload, err := executor.OpenBackup(ctx, selection)
	if err != nil {
		return errLocalTarget
	}
	defer func() { _ = workload.Close() }()
	if b.cmd.action == "restore" {
		return b.restore(ctx, workload)
	}
	source := backupstream.WorkloadDump{Origin: workload.Origin()}
	if b.cmd.kind == "volume" {
		source.Volume = workload
	} else {
		source.Database = workload
	}
	return b.create(ctx, source, workload.Held, time.Now().UTC())
}
