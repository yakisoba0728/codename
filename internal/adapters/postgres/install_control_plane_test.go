package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
)

// Only row reads are implemented. A write during these installation checks
// would call an unimplemented transaction method.
type installReadTx struct {
	pgx.Tx
	rows []installRow
}

type installRow func(...any) error

func (r installRow) Scan(dest ...any) error { return r(dest...) }

func (tx *installReadTx) QueryRow(context.Context, string, ...any) pgx.Row {
	next := tx.rows[0]
	tx.rows = tx.rows[1:]
	return next
}

func TestInstallCatalogStopsBeforeWrites(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		offset                              time.Duration
		cannotProvision, existing, occupied bool
	}{
		{name: "blank"},
		{name: "clock", offset: 2 * time.Minute},
		{name: "permission", cannotProvision: true},
		{name: "roles", existing: true},
		{name: "occupied", occupied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &installReadTx{rows: []installRow{
				func(dst ...any) error {
					*dst[0].(*time.Time) = time.Now().Add(tc.offset)
					*dst[1].(*bool) = !tc.cannotProvision
					*dst[2].(*bool) = tc.existing
					return nil
				},
				func(dst ...any) error { *dst[0].(*bool) = tc.occupied; return nil },
			}}
			err := checkInstallCatalog(t.Context(), tx, nil)
			if (err == nil) != (tc.name == "blank") {
				t.Fatalf("target preflight: %v", err)
			}
			if (len(tx.rows) == 0) != (tc.name == "blank" || tc.occupied) {
				t.Fatal("unexpected follow-up query")
			}
		})
	}
}

func TestInstallResumeRequiresMatchingInitialState(t *testing.T) {
	for _, tc := range []struct {
		name          string
		query         error
		matches, fail bool
	}{
		{name: "uninitialized", query: pgx.ErrNoRows},
		{name: "same unfinished installation", matches: true},
		{name: "different setup", fail: true},
		{name: "unavailable", query: errors.New("unavailable"), fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &installReadTx{rows: []installRow{func(dst ...any) error { *dst[0].(*bool) = tc.matches; return tc.query }}}
			done, err := matchesInitialInstallation(t.Context(), tx, InitialInstallation{ID: work.ID{1}})
			if done != tc.matches || (err != nil) != tc.fail {
				t.Fatalf("resume = %t, %v", done, err)
			}
		})
	}
}
