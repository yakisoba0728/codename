//go:build !windows

package rest

import "os"

func shareSSHFixture(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}
