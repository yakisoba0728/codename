package journal

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestBackupHistoryRequiresExistingEnrolledJournal(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "journal.db")
	agent := work.ID{1}
	if _, err := OpenAppliedHistory(ctx, path, agent); err == nil {
		t.Fatal("accepted absent journal")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created a journal")
	}
	j, err := Open(ctx, path, agent.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = j.Close() }()
	if _, err := OpenAppliedHistory(ctx, path, work.ID{2}); err == nil {
		t.Fatal("accepted another node")
	}
	history, err := OpenAppliedHistory(ctx, path, agent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = history.Close() }()
	if _, err = history.LastApplied(ctx, work.ID{3}); err != nil {
		t.Fatal(err)
	}
	if _, err = history.reader.db.ExecContext(ctx, "UPDATE journal SET counter=counter WHERE id=1"); err == nil {
		t.Fatal("backup reader can modify state")
	}
}
