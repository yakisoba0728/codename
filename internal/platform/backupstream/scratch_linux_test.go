package backupstream

import (
	"errors"
	"math"
	"os"
	"testing"
)

func TestArchiveScratchCapacity(t *testing.T) {
	for _, tc := range []struct {
		blocks          uint64
		blockSize, size int64
		want            bool
	}{
		{0, 4096, 1, false},
		{1, 4096, 4096, true},
		{1, 4096, 4097, false},
		{2, 4096, 4097, true},
		{math.MaxUint64, 4096, math.MaxInt64, true},
		{math.MaxUint64, 0, 1, false},
	} {
		if got := scratchFits(tc.blocks, tc.blockSize, tc.size); got != tc.want {
			t.Errorf("scratchFits(%d, %d, %d) = %t", tc.blocks, tc.blockSize, tc.size, got)
		}
	}
}

func TestArchiveScratchUnlinkedBeforeWriteAndCloseErrorsPreserved(t *testing.T) {
	a, err := NewArchive(memoryObjects{}, privateDir(t), ObjectSize)
	must(t, err)
	failure := errors.New("archive operation failed")
	err = a.withScratch(func(file *os.File) error {
		if _, err := os.Lstat(file.Name()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a crash could leave a named archive behind: %v", err)
		}
		_, err := file.WriteString("archive fixture")
		must(t, err)
		must(t, file.Close())
		return failure
	})
	requireError(t, err, failure)
	requireError(t, err, os.ErrClosed)
}
