package journal

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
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
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var bound string
	var version uint32
	if db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version) != nil || version != SchemaVersion ||
		db.QueryRowContext(ctx, "SELECT agent_id FROM journal WHERE id=1").Scan(&bound) != nil || bound != agent.String() {
		return nil, errors.Join(workcodec.ErrJournalDiverged, db.Close())
	}
	return &AppliedHistory{reader: &Journal{db: db}}, nil
}

func (h *AppliedHistory) LastApplied(ctx context.Context, resource work.ID) (runtime.AppliedResource, error) {
	return h.reader.LastApplied(ctx, resource)
}

func (h *AppliedHistory) Close() error { return h.reader.Close() }
