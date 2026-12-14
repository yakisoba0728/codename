package bootstrap

import (
	"math"
	"os"
	"syscall"
)

func availableDiskBytes(path string) (uint64, bool) {
	var stats syscall.Statfs_t
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() || syscall.Statfs(path, &stats) != nil {
		return 0, false
	}
	size := stats.Frsize
	if size == 0 {
		size = stats.Bsize
	}
	if size <= 0 || stats.Bavail > math.MaxUint64/uint64(size) {
		return 0, false
	}
	return stats.Bavail * uint64(size), true
}
