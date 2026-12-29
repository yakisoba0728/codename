//go:build !windows

// Package fileaccess prepares disposable permission fixtures for client tests.
package fileaccess

import (
	"os"
	"testing"
)

// Share grants the selected access on a disposable test file.
func Share(t testing.TB, path string, mode os.FileMode) error {
	t.Helper()
	return os.Chmod(path, mode)
}
