package postgres

import (
	"errors"
	"io"
	"math"
	"testing"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/ports"
)

func TestStreamEntryStopsAtTheUpperBound(t *testing.T) {
	store := &IdentityStore{}
	for _, after := range []uint64{42, math.MaxUint64} {
		item, err := store.NextStreamEntry(t.Context(), ports.StreamFilter{}, after, after)
		if !errors.Is(err, io.EOF) || item != (ports.StreamEntry{}) {
			t.Errorf("entry after %d = %+v, %v, want an empty entry and EOF", after, item, err)
		}
	}
}

func TestStreamEntryRespectsGapAndLogPositions(t *testing.T) {
	for _, position := range []int64{1, 87, math.MaxInt64} {
		end := streamPosition(position)
		row := sqlgen.ReadStreamEntryRow{Position: position, StreamType: "runtime", SafeText: "ready"}
		target := ports.StreamTarget{}
		entry, err := streamItem(row, target, end-2, end-1)
		if !errors.Is(err, io.EOF) || entry != (ports.StreamEntry{}) {
			t.Fatalf("log past upper bound %d = %+v, %v", end-1, entry, err)
		}
		row.GapReason = "spool-limit"
		entry, err = streamItem(row, target, end-2, end-1)
		if err != nil || entry.Position != end-1 || entry.GapReason != row.GapReason || entry.SafeText != "" {
			t.Fatalf("gap at upper bound %d = %+v, %v", end-1, entry, err)
		}
		entry, err = streamItem(row, target, end-1, end)
		if err != nil || entry.Position != end || entry.GapReason != "" || entry.SafeText != row.SafeText {
			t.Fatalf("resume after gap %d = %+v, %v", end-1, entry, err)
		}
	}
}
