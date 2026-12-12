package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type historyTimes struct {
	sqlgen.DBTX
	values []pgtype.Timestamptz
}

func (db *historyTimes) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	for _, arg := range args {
		if value, ok := arg.(pgtype.Timestamptz); ok {
			db.values = append(db.values, value)
		}
	}
	return nil, pgx.ErrNoRows
}

func TestHistoryTimeBounds(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	before := at.Add(time.Second)
	for _, endpoint := range []struct {
		name string
		read func(context.Context, *sqlgen.Queries, ports.HistoryQuery) ([]ports.HistoryRecord, error)
	}{
		{"operations", readOperationHistory},
		{"events", readEventHistory},
		{"audit", readAuditHistory},
	} {
		for _, tc := range []struct {
			name                             string
			from, until, wantFrom, wantUntil time.Time
		}{
			{"unbounded", time.Time{}, time.Time{}, time.Time{}, time.Time{}},
			{"exact", at, at.Add(time.Microsecond), at, at.Add(time.Microsecond)},
			{"include one instant", at.Add(-time.Nanosecond), at.Add(time.Nanosecond), at, at.Add(time.Microsecond)},
			{"between instants", at.Add(time.Nanosecond), at.Add(999 * time.Nanosecond), at.Add(time.Microsecond), at.Add(time.Microsecond)},
		} {
			t.Run(endpoint.name+"/"+tc.name, func(t *testing.T) {
				db := &historyTimes{}
				input := ports.HistoryQuery{From: tc.from, Until: tc.until, Before: before}
				_, err := endpoint.read(t.Context(), sqlgen.New(db), input)
				if !errors.Is(err, pgx.ErrNoRows) {
					t.Fatal(err)
				}
				want := []pgtype.Timestamptz{timestamp(tc.wantFrom), timestamp(tc.wantUntil), timestamp(before)}
				if !slices.Equal(db.values, want) {
					t.Fatalf("from, until, cursor = %v, want %v", db.values, want)
				}
			})
		}
	}
}
