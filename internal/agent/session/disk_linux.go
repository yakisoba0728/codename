package session

import (
	"math"
	"syscall"
)

func readDisk() *int64 {
	var stat syscall.Statfs_t
	if syscall.Statfs("/", &stat) != nil {
		return nil
	}
	size := stat.Frsize
	if size == 0 {
		size = stat.Bsize
	}
	return diskUsed(stat.Blocks, stat.Bfree, int64(size))
}

func diskUsed(blocks, free uint64, size int64) *int64 {
	if size <= 0 || blocks == 0 || blocks < free || blocks-free > math.MaxInt64/uint64(size) {
		return nil
	}
	return new(int64(blocks-free) * size)
}
