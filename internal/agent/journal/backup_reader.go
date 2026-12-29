package journal

import (
	"context"
	"os"
	"path/filepath"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

// AppliedHistory exposes only committed receipts. A backup command must
// neither initialize a missing agent journal nor change its schema.
type AppliedHistory struct{ reader *Journal }

func OpenAppliedHistory(ctx context.Context, path string, agent work.ID) (*AppliedHistory, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || agent == (work.ID{}) {
		return nil, workcodec.ErrJournalDiverged
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || !validate.OwnedByRootOrUser(info) {
		return nil, workcodec.ErrJournalDiverged
	}
	return openAppliedHistory(ctx, path, agent)
}

func (h *AppliedHistory) LastApplied(ctx context.Context, resource work.ID) (runtime.AppliedResource, error) {
	return h.reader.LastApplied(ctx, resource)
}

func (h *AppliedHistory) Close() error { return h.reader.Close() }
