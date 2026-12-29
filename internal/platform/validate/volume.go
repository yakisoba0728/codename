package validate

import (
	"math"
	"strconv"
)

// VolumeBytes parses the VolumeClaim size shared by the API, planner and CLI.
// The result must fit the positive signed bigint used for durable storage.
func VolumeBytes(size string) int64 {
	if len(size) < 3 || len(size) > 16 || size[0] < '1' || size[0] > '9' {
		return 0
	}
	n, err := strconv.ParseInt(size[:len(size)-2], 10, 64)
	multiplier := map[string]int64{"Mi": 1 << 20, "Gi": 1 << 30, "Ti": 1 << 40}[size[len(size)-2:]]
	if err != nil || multiplier == 0 || n <= 0 || n > math.MaxInt64/multiplier {
		return 0
	}
	return n * multiplier
}
