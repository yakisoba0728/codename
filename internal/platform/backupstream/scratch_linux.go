package backupstream

import (
	"errors"
	"os"
	"syscall"
)

var ErrScratchSpace = errors.New("insufficient space for encrypted backup dump")

func checkScratchSpace(file *os.File, size int64) error {
	var stats syscall.Statfs_t
	if err := syscall.Fstatfs(int(file.Fd()), &stats); err != nil {
		return &os.PathError{Op: "fstatfs", Path: file.Name(), Err: err}
	}
	blockSize := stats.Frsize
	if blockSize == 0 {
		blockSize = stats.Bsize
	}
	if !scratchFits(stats.Bavail, int64(blockSize), size) {
		return ErrScratchSpace
	}
	return nil
}

func scratchFits(blocks uint64, blockSize, size int64) bool {
	// Round the signed dump size up to whole blocks without overflowing.
	return blockSize > 0 && size > 0 && blocks >= uint64((size-1)/blockSize)+1
}
