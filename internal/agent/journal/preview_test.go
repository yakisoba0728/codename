package journal

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestPreviewJournalSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "journal.sqlite")
	j, err := Open(ctx, path, agentID)
	check(t, err)
	now := time.Now().UTC()
	org, ticket := work.ID{1}, work.ID{2}
	floor := previewaccess.Floor{Trust: 2, Sequence: 5, Issued: now.UnixMicro()}
	check(t, j.AdvancePreview(ctx, org, floor))
	expiry := now.Add(time.Minute).UnixMicro()
	check(t, j.ConsumePreview(ctx, org, ticket, expiry, now))
	check(t, j.Close())
	j, err = Open(ctx, path, agentID)
	check(t, err)
	defer func() { check(t, j.Close()) }()
	if !errors.Is(j.ConsumePreview(ctx, org, ticket, expiry, now), previewaccess.ErrDenied) {
		t.Fatal("one-use exchange was replayed")
	}
	if !errors.Is(j.ConsumePreview(ctx, org, work.ID{3}, expiry, now.Add(time.Minute)), previewaccess.ErrDenied) {
		t.Fatal("expired exchange")
	}
	check(t, j.AdvancePreview(ctx, org, floor))
	old := floor
	old.Sequence--
	if !errors.Is(j.AdvancePreview(ctx, org, old), previewaccess.ErrStale) {
		t.Fatal("forgot floor")
	}
	check(t, j.AdvancePreview(ctx, work.ID{4}, old))
	other := floor
	other.Digest[0] = 1
	if !errors.Is(j.AdvancePreview(ctx, org, other), previewaccess.ErrConflict) {
		t.Fatal("conflict ignored")
	}
	old.Trust++
	check(t, j.AdvancePreview(ctx, org, old))
	if !errors.Is(j.AdvancePreview(ctx, org, floor), previewaccess.ErrStale) {
		t.Fatal("accepted old trust")
	}
}
