package validate

import (
	"path"
	"strings"
)

const WorkloadEntrypoint = "/usr/local/bin/codename-entrypoint"

// ValidMountPath applies the D-025 container-side mount rules shared by native specs and Compose.
func ValidMountPath(value string) bool {
	if !strings.HasPrefix(value, "/") || value == "/" || path.Clean(value) != value ||
		Text(value, 128) != nil || strings.Contains(value, "\\") {
		return false
	}
	for _, denied := range []string{"/proc", "/sys", "/dev", "/run/secrets", WorkloadEntrypoint} {
		if MountPathsOverlap(denied, value) {
			return false
		}
	}
	return true
}

// MountPathsOverlap reports whether two mount paths are equal or one lies under the other.
func MountPathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}
